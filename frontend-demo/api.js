const base = document.querySelector('meta[name="api-base"]').content.trim().replace(/\/+$/, "");
const tasks = "/api/v1/tasks";
const taskPath = (id) => `${tasks}/${encodeURIComponent(id)}`;

export class ApiError extends Error {
  constructor(status, code, message, retryAfter = 0) {
    super(message || code || `HTTP ${status}`);
    this.status = status;
    this.code = code;
    this.retryAfter = retryAfter;
  }
}

function retryDelay(header) {
  if (!header) return 0;
  const seconds = Number(header);
  const delay = Number.isFinite(seconds) ? seconds * 1000 : Date.parse(header) - Date.now();
  return Math.max(0, delay || 0);
}

async function request(path, { token, signal, method = "GET", body, timeout = 15000, download = false } = {}) {
  const headers = {};
  if (token) headers.Authorization = `Bearer ${token}`;
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const deadline = AbortSignal.timeout(timeout);
  try {
    const response = await fetch(`${base}${path}`, {
      method, headers, body: JSON.stringify(body),
      signal: signal ? AbortSignal.any([signal, deadline]) : deadline,
    });
    if (response.ok) {
      if (download) {
        const name = response.headers.get("Content-Disposition")?.match(/filename="([\w.-]+\.md)"/i)?.[1];
        return { name, blob: await response.blob() };
      }
      return await response.json();
    }
    let detail;
    if (response.headers.get("Content-Type")?.includes("application/json")) {
      detail = (await response.json())?.error;
    }
    throw new ApiError(response.status, detail?.code, detail?.message, retryDelay(response.headers.get("Retry-After")));
  } catch (error) {
    if (signal?.aborted || error instanceof ApiError) throw error;
    if (deadline.aborted) throw new ApiError(504, "timeout", "请求超时");
    if (error instanceof SyntaxError) throw new ApiError(502, "invalid_response", "后端返回了无法读取的响应");
    throw new ApiError(0, "network_error", "无法连接后端，请检查服务和跨域配置");
  }
}

export const api = {
  login: (body, signal) => request("/api/v1/auth/login", { method: "POST", body, signal }),
  register: (body, signal) => request("/api/v1/auth/register", { method: "POST", body, signal }),
  createTask: (body, options) => request(tasks, { ...options, method: "POST", body, timeout: 600000 }),
  task: (id, options) => request(taskPath(id), options),
  answers: (id, answers, options) => request(`${taskPath(id)}/clarify/answers`, { ...options, method: "POST", body: { answers } }),
  advance: (id, options) => request(`${taskPath(id)}/advance`, { ...options, method: "POST" }),
  messages: (id, cursor, options) => request(`${taskPath(id)}/messages?${new URLSearchParams({ since: cursor })}`, options),
  runs: (id, options) => request(`${taskPath(id)}/runs`, options),
  document: (id, options) => request(`${taskPath(id)}/document`, options),
  export: (id, options) => request(`${taskPath(id)}/export`, { ...options, download: true }),
};
