const http = require("node:http");


const server = http.createServer(async (req, res) => {
  if (req.method !== "POST" || req.url !== "/v1/chat/completions") {
    res.writeHead(404).end();
    return;
  }

  let body = "";
  req.setEncoding("utf8");
  for await (const chunk of req) body += chunk;

  const { model, messages } = JSON.parse(body);
  const prompt = messages[0].content;
  let content = "建议支持关键词搜索，并在结果里展示来源引用。";

  if (prompt.includes('"questions"')) {
    content = JSON.stringify({
      questions: [{ from: "analyst", category: "user", text: "谁负责维护知识库？" }],
    });
  } else if (prompt.includes("disputes")) {
    content = JSON.stringify({
      summary: "首版支持知识搜索和来源引用。",
      disputes: [],
      modules: [{ name: "知识检索", responsibility: "搜索并展示来源引用" }],
      tech_choices: [],
      open_issues: [],
    });
  }

  console.log(`收到模型请求 ${model}`);
  res.writeHead(200, { "Content-Type": "application/json; charset=utf-8" });
  res.end(JSON.stringify({
    choices: [{ message: { role: "assistant", content }, finish_reason: "stop" }],
    usage: { prompt_tokens: 10, completion_tokens: 15 },
  }));
});

server.listen(18081, "127.0.0.1", () => {
  console.log("模拟模型已启动 http://127.0.0.1:18081/v1");
});