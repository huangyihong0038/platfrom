// Runs a standalone Kimi API probe and reports timing for each network stage.
"use strict";

const { spawnSync } = require("node:child_process");
const { readFileSync } = require("node:fs");
const { resolve } = require("node:path");
const { parseArgs } = require("node:util");

const settingsPath = resolve(__dirname, "../.vscode/settings.json");
const defaultBaseUrl = "https://api.moonshot.cn/v1";
const kimiHosts = new Set(["api.moonshot.cn", "api.moonshot.ai"]);

function readTerminalSettings() {
  let source;
  try {
    source = readFileSync(settingsPath, "utf8").replace(/^\uFEFF/, "");
  } catch (error) {
    if (error.code === "ENOENT") return {};
    throw error;
  }

  const withoutComments = source.replace(
    /"(?:\\[\s\S]|[^"\\])*"|\/\/[^\r\n]*|\/\*[\s\S]*?\*\//g,
    (token) => token.startsWith('"') ? token : " ",
  );
  const json = withoutComments.replace(
    /"(?:\\[\s\S]|[^"\\])*"|,(?=\s*[}\]])/g,
    (token) => token === "," ? " " : token,
  );

  try {
    return JSON.parse(json)["terminal.integrated.env.windows"] ?? {};
  } catch {
    throw new Error("Could not parse the VS Code settings file.");
  }
}

function positiveInteger(value, name) {
  const number = Number(value);
  if (!Number.isSafeInteger(number) || number <= 0) {
    throw new Error(name + " must be a positive integer.");
  }
  return number;
}

function curlRequest(url, method, apiKey, timeout, payload) {
  const config = ['header = ' + JSON.stringify("Authorization: Bearer " + apiKey)];
  if (payload) {
    config.push('header = "Content-Type: application/json"');
    config.push("data-binary = " + JSON.stringify(JSON.stringify(payload)));
  }

  const result = spawnSync("curl.exe", [
    "--disable", "--silent", "--show-error", "--config", "-",
    "--request", method, "--max-time", String(timeout),
    "--output", "-", "--write-out", "\n%{json}", url.href,
  ], {
    input: config.join("\n") + "\n",
    encoding: "utf8",
    maxBuffer: 4 * 1024 * 1024,
    timeout: timeout * 1000 + 2000,
    windowsHide: true,
  });

  if (result.error) {
    throw new Error("Could not run curl: " + result.error.code);
  }
  const output = result.stdout.trimEnd();
  const metadataStart = output.lastIndexOf("\n") + 1;
  let timing;
  try {
    timing = JSON.parse(output.slice(metadataStart));
  } catch {
    throw new Error("curl did not return timing data (exit " + result.status + ").");
  }

  const transportReady = timing.time_appconnect > 0;
  const responseReceived = timing.http_code > 0;
  const milliseconds = (seconds) => Math.round(seconds * 1000);
  const durations = {
    dns: timing.time_namelookup > 0 ? milliseconds(timing.time_namelookup) : null,
    tcp: timing.time_connect > 0 ? milliseconds(timing.time_connect - timing.time_namelookup) : null,
    tls: transportReady ? milliseconds(timing.time_appconnect - timing.time_connect) : null,
    waitingForHeaders: transportReady
      ? milliseconds((responseReceived ? timing.time_starttransfer : timing.time_total) - timing.time_pretransfer)
      : null,
    readingBody: responseReceived ? milliseconds(timing.time_total - timing.time_starttransfer) : null,
    total: milliseconds(timing.time_total),
  };
  console.log(JSON.stringify({ method, path: url.pathname, httpStatus: timing.http_code, curlExit: result.status, milliseconds: durations }));

  if (result.status !== 0) {
    const layer = result.status === 6 ? "DNS"
      : responseReceived ? "response body"
        : transportReady ? "waiting for response headers"
          : "connection or TLS";
    const detail = String(timing.errormsg ?? "").replaceAll(apiKey, "[redacted]");
    throw new Error(layer + " failed: " + detail);
  }

  let body;
  try {
    body = JSON.parse(output.slice(0, metadataStart));
  } catch {
    throw new Error("HTTP " + timing.http_code + " returned a non-JSON response.");
  }
  if (timing.http_code < 200 || timing.http_code >= 300) {
    const message = String(body?.error?.message ?? "").replaceAll(apiKey, "[redacted]");
    throw new Error("HTTP " + timing.http_code + ": " + message.replace(/[\r\n]/g, " ").slice(0, 240));
  }
  return body;
}

function main() {
  const { values } = parseArgs({
    options: {
      model: { type: "string", default: "kimi-k3.1-pro" },
      timeout: { type: "string", default: "120" },
      "max-tokens": { type: "string", default: "1024" },
      "prompt-file": { type: "string" },
    },
  });
  const timeout = positiveInteger(values.timeout, "--timeout");
  const maxTokens = positiveInteger(values["max-tokens"], "--max-tokens");
  const settings = readTerminalSettings();
  const apiKey = (process.env.LLM_PROVIDER_KIMI_API_KEY ?? settings.LLM_PROVIDER_KIMI_API_KEY ?? "").trim();
  if (!apiKey || /[\x00-\x20\x7f]/.test(apiKey)) {
    throw new Error("Set a valid LLM_PROVIDER_KIMI_API_KEY in the terminal or VS Code settings.");
  }
  const baseUrl = process.env.LLM_PROVIDER_KIMI_BASE_URL ?? settings.LLM_PROVIDER_KIMI_BASE_URL ?? defaultBaseUrl;
  const base = new URL(baseUrl);
  if (base.protocol !== "https:" || !kimiHosts.has(base.hostname) || base.port ||
      base.username || base.password || base.search || base.hash || !/^\/v1\/?$/.test(base.pathname)) {
    throw new Error("Use an official Kimi API base URL ending in /v1.");
  }
  base.pathname = "/v1/";

  const prompt = values["prompt-file"]
    ? readFileSync(values["prompt-file"], "utf8").trim()
    : "一个待办应用支持添加、删除待办和标记完成。请说明一个潜在风险，只用一句话回答。";
  if (!prompt) throw new Error("The prompt is empty.");

  console.log("Model: " + values.model + ", timeout: " + timeout + "s, max_tokens: " + maxTokens);
  const models = curlRequest(new URL("models", base), "GET", apiKey, timeout);
  if (!Array.isArray(models.data) || !models.data.some((model) => model.id === values.model)) {
    throw new Error("The configured API key does not list model " + values.model + ".");
  }

  // Match the backend's current non-streaming reviewer payload.
  const response = curlRequest(new URL("chat/completions", base), "POST", apiKey, timeout, {
    model: values.model,
    messages: [
      { role: "system", content: "你是评审。指出方案的风险和遗漏，回答尽量简短。" },
      { role: "user", content: prompt },
    ],
    temperature: 1,
    max_tokens: maxTokens,
  });
  const choice = response.choices?.[0];
  const hasContent = typeof choice?.message?.content === "string" && choice.message.content.trim() !== "";
  console.log(JSON.stringify({
    model: response.model ?? values.model,
    finishReason: choice?.finish_reason ?? null,
    hasContent,
    usage: response.usage ?? null,
  }));
  if (!hasContent) throw new Error("Kimi returned no final content.");
}

try {
  main();
} catch (error) {
  console.error("Kimi check failed: " + error.message);
  process.exitCode = 1;
}
