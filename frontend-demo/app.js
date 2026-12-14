import { api } from "./api.js";
import {
  clearSession, consumeReturnTo, forgetTask, getRecentTasks, getSession,
  rememberReturnTo, rememberTask, saveSession,
} from "./store.js";

const app = document.querySelector("#app");
const stages = [
  { title: "需求澄清", icon: "list" },
  { title: "模块与选型讨论", icon: "message" },
  { title: "文档产出", icon: "file" },
];
const taskStates = {
  created: ["正在准备澄清", 0],
  clarifying: ["待补充需求", 0],
  clarifying_answered: ["待开始讨论", 1],
  discussing: ["讨论中", 1],
  summarizing: ["正在生成文档", 2],
  done: ["文档已就绪", 2],
  failed: ["任务失败", 0],
};
const agents = {
  analyst: ["产品分析师", "list", "analyst"],
  architect: ["架构师", "layers", "architect"],
  reviewer: ["评审者", "shield", "reviewer"],
  controller: ["主控 Agent", "sparkle", "orchestrator"],
  orchestrator: ["主控 Agent", "sparkle", "orchestrator"],
};
const kinds = { question: "澄清问题", answer: "澄清回答", opinion: "讨论意见", conclusion: "阶段结论" };
const runStates = {
  queued: "等待中", running: "执行中", completed: "已完成",
  failed: "失败", cancelled: "已取消", interrupted: "已中断",
};
const dateFormat = new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "short" });
const stallTimeout = 10 * 60 * 1000;
const registrationErrors = {
  invalid_email: ["email", "请输入有效的邮箱地址。"],
  email_exists: ["email", "该邮箱已注册，请直接登录。"],
  invalid_name: ["name", "请输入 1 至 64 个字符的姓名。"],
  weak_password: ["password", "密码长度须为 8 至 72 字节。"],
};
let active;

function escapeHtml(value) {
  return String(value ?? "").replace(/[&<>"']/g, (char) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  })[char]);
}

function formatDate(value) {
  const time = Date.parse(value);
  return Number.isFinite(time) ? dateFormat.format(time) : "";
}

function icon(name) {
  return `<canvas class="icon" width="48" height="48" data-icon="${name}" aria-hidden="true"></canvas>`;
}

function heading(name, title) {
  return `<div class="panel-title"><span class="heading-icon">${icon(name)}</span><h2>${escapeHtml(title)}</h2></div>`;
}

function status(statusCode) {
  const [label, stage] = Object.hasOwn(taskStates, statusCode) ? taskStates[statusCode] : ["等待状态", 0];
  const color = statusCode === "failed" ? "failed" : ["clarify", "discuss", "document"][stage];
  return `<span class="status" data-stage="${color}"><span class="dot" aria-hidden="true"></span>${label}</span>`;
}

function taskHash(id) {
  return `#/task/${encodeURIComponent(id)}`;
}

function routeFor(hash) {
  const match = /^#\/task\/([^/]+)$/.exec(hash);
  if (match) {
    try {
      return { page: "task", id: decodeURIComponent(match[1]) };
    } catch {
      return null;
    }
  }
  if (["#/login", "#/register", "#/new", "#/history", "#/documents"].includes(hash)) return { page: hash.slice(2) };
  return null;
}

function defaultHash(session) {
  const recent = getRecentTasks(session.principal.subject)[0];
  return recent ? taskHash(recent.id) : "#/new";
}

function navigate(hash, replace = false) {
  if (location.hash !== hash) history[replace ? "replaceState" : "pushState"](null, "", hash);
  openRoute();
}

function isCurrent(view) {
  return active === view && location.hash === view.hash && !view.controller.signal.aborted;
}

function openRoute() {
  let session = getSession();
  const expired = session && Date.parse(session.expires_at) <= Date.now();
  const formerSubject = expired ? session.principal.subject : null;
  if (expired) {
    clearSession();
    session = null;
  }

  let hash = location.hash;
  let route = routeFor(hash);
  const entryPage = route?.page === "login" || route?.page === "register";
  if (!session && !entryPage) {
    if (route) rememberReturnTo(hash, formerSubject);
    hash = "#/login";
  } else if (session && (!route || entryPage)) {
    hash = defaultHash(session);
  }
  if (hash !== location.hash) history.replaceState(null, "", hash);
  route = routeFor(hash);
  if (active?.hash === hash && active.session?.token === session?.token) return;

  if (active) {
    active.controller.abort();
    stopPoll(active);
    clearTimeout(active.actionTimer);
  }
  const view = {
    ...route, hash, session, controller: new AbortController(),
    cursor: "", messageIds: new Set(), runsKey: "", task: null, documentState: "",
    busy: false, actionRetryAt: 0, pollAfter: 0, pollFailures: 0, pollFinished: false,
    progressAt: 0, advancingAt: 0,
  };
  active = view;
  renderPage(view);
  if (expired) notice("action", "登录已过期，请重新登录。", "warning");
  if (view.page === "task") queuePoll(view);
  app.querySelector("#main").focus({ preventScroll: true });
  window.scrollTo(0, 0);
}

function recentLinks(view) {
  return getRecentTasks(view.session.principal.subject).map((task) =>
    `<a class="recent-item" href="${escapeHtml(taskHash(task.id))}"${task.id === view.id ? ' aria-current="true"' : ""}>
      <span class="recent-title">${escapeHtml(task.requirement)}</span>
    </a>`).join("") || '<p class="recent-empty">暂无任务</p>';
}

function navLink(view, page, name, label) {
  return `<a class="nav-item" href="#/${page}"${view.page === page ? ' aria-current="page"' : ""}>${icon(name)} ${label}</a>`;
}

function field(name, label, options = {}) {
  const { type = "text", required = false, multiline = false, value = "", help = "", showError = false } = options;
  const autocomplete = options.autocomplete ?? { email: "username", password: "current-password" }[type];
  const descriptions = [help && `${name}-help`, showError && `${name}-error`].filter(Boolean).join(" ");
  const attrs = `class="field" name="${name}" id="${name}"${required ? " required" : ""}${descriptions ? ` aria-describedby="${descriptions}"` : ""}`;
  const input = multiline
    ? `<textarea ${attrs}>${escapeHtml(value)}</textarea>`
    : `<input ${attrs} type="${type}"${autocomplete ? ` autocomplete="${autocomplete}"` : ""}>`;
  return `<div class="form-field"><label for="${name}">${escapeHtml(label)}</label>${input}
    ${help ? `<small id="${name}-help">${escapeHtml(help)}</small>` : ""}
    ${showError ? `<small class="field-error" id="${name}-error" hidden></small>` : ""}</div>`;
}

function entryPage(view) {
  const registering = view.page === "register";
  const passwordOptions = registering
    ? { autocomplete: "new-password", help: "8 至 72 字节，中文等字符会占用多个字节。", showError: true }
    : {};
  return `<main class="entry-layout" id="main" tabindex="-1">
    <div class="entry-card">
      <div class="login-brand"><span class="brand-mark">${icon("brand")}</span>产品主控台</div>
      <section class="panel login-panel">
        <header class="form-heading"><h1>${registering ? "注册账号" : "登录工作区"}</h1></header>
        <div class="form-notice" data-notice="action" role="status" hidden></div>
        <form id="${view.page}-form">
          <div class="form-fields">
            ${registering ? field("name", "姓名", { required: true, autocomplete: "name", showError: true }) : ""}
            ${field("email", "邮箱", { type: "email", required: true, showError: registering })}
            ${field("password", "密码", { type: "password", required: true, ...passwordOptions })}
            ${registering ? field("confirm_password", "确认密码", {
              type: "password", required: true, autocomplete: "new-password", showError: true,
            }) : ""}
          </div>
          <footer class="panel-footer">
            <p>${registering ? '已有账号？<a href="#/login">返回登录</a>' : '还没有账号？<a href="#/register">注册账号</a>'}</p>
            <button class="button button-primary" type="submit" data-request>${registering ? "注册" : "登录"}</button>
          </footer>
        </form>
      </section>
    </div>
  </main>`;
}

function newPage() {
  return `<section class="panel new-panel">
    <header class="form-heading"><h1>新建任务</h1><p>提交产品诉求后，平台会生成澄清问题。</p></header>
    <form id="create-form">
      <div class="form-fields">
        ${field("requirement", "产品诉求", { multiline: true, required: true })}
        <div class="form-columns">
          ${field("backend_language", "后端语言")}
          ${field("database", "数据库")}
        </div>
        ${field("notes", "技术备注", { multiline: true, help: "可留空，多条备注每行一条。" })}
      </div>
      <footer class="panel-footer"><button class="button button-primary" type="submit" data-request>创建任务</button></footer>
    </form>
  </section>`;
}

function listing(view) {
  const documents = view.page === "documents";
  const tasks = getRecentTasks(view.session.principal.subject).filter((task) => !documents || task.status === "done");
  return `<header class="list-heading"><h1>${documents ? "产出文档" : "任务历史"}</h1><p>本浏览器最近打开的任务</p></header>
    <section class="panel listing">${tasks.map((task) => `<a class="list-item" href="${escapeHtml(taskHash(task.id))}">
      <span class="heading-icon">${icon(documents ? "file" : "list")}</span>
      <span class="list-item-copy"><strong>${escapeHtml(task.requirement)}</strong><small>${formatDate(task.created_at)}</small></span>
      ${status(task.status)}
    </a>`).join("") || '<p class="empty-state">暂无记录。</p>'}</section>`;
}

function taskPage() {
  return `<p id="task-loading" class="panel empty-state" role="status">正在读取任务…</p>
    <div id="task-missing" class="panel empty-state" hidden>任务不存在或已删除。 <a href="#/new">新建任务</a></div>
    <div id="task-content" hidden>
      <section id="task-hero" class="hero" aria-labelledby="task-title"></section>
      <section id="task-steps" aria-label="产出流程"></section>
      <div id="task-controls"></div>
      <section class="panel document-panel" id="task-document" hidden></section>
      <div class="details">
        <section class="panel">
          <header class="panel-heading">${heading("message", "任务消息")}</header>
          <div id="messages" class="message-list" role="log" aria-label="任务消息"></div>
          <p id="messages-empty" class="empty-state">暂无消息。</p>
        </section>
        <section class="panel">
          <header class="panel-heading">${heading("clock", "执行记录")}</header>
          <div id="runs" class="run-list"><p class="muted">暂无执行记录。</p></div>
        </section>
      </div>
    </div>`;
}

function renderPage(view) {
  if (view.page === "login" || view.page === "register") {
    app.innerHTML = entryPage(view);
  } else {
    const titles = { new: "新建任务", task: "任务详情", history: "任务历史", documents: "产出文档" };
    const main = view.page === "new" ? newPage() : view.page === "task" ? taskPage() : listing(view);
    app.innerHTML = `<div class="shell">
      <aside class="sidebar" id="sidebar">
        <a class="brand" href="${escapeHtml(defaultHash(view.session))}"><span class="brand-mark">${icon("brand")}</span>产品主控台</a>
        <nav class="nav-list" aria-label="工作区">
          ${navLink(view, "new", "plus", "新建任务")}
          ${navLink(view, "history", "clock", "任务历史")}
          ${navLink(view, "documents", "file", "产出文档")}
        </nav>
        <section class="recent" aria-labelledby="recent-label">
          <p id="recent-label" class="side-caption">最近任务</p>
          <div class="recent-list">${recentLinks(view)}</div>
        </section>
      </aside>
      <button class="mobile-overlay" type="button" data-action="menu" aria-label="关闭导航"></button>
      <div class="workspace">
        <header class="topbar">
          <div class="breadcrumb">
            <button class="icon-button mobile-menu" type="button" data-action="menu" aria-label="打开导航" aria-controls="sidebar" aria-expanded="false">${icon("menu")}</button>
            <strong>${titles[view.page]}</strong>
          </div>
          <button class="button button-secondary" type="button" data-action="logout">退出登录</button>
        </header>
        <main class="content" id="main" tabindex="-1">
          <div data-notice="action" role="status" hidden></div>
          <div data-notice="poll" role="status" hidden></div>
          ${main}
        </main>
      </div>
    </div>`;
  }
  window.drawIcons(app);
}

function notice(channel, message, tone = "info", retry = false) {
  const box = app.querySelector(`[data-notice="${channel}"]`);
  box.className = `notice ${tone}`;
  box.textContent = message;
  box.hidden = !message;
  if (retry) {
    const button = document.createElement("button");
    button.className = "button button-secondary";
    button.type = "button";
    button.dataset.action = "refresh";
    button.textContent = "重新查询";
    box.append(button);
  }
}

function errorLabel(error) {
  const labels = {
    invalid_credentials: "邮箱或密码不正确。",
    forbidden: "当前账号没有权限执行此操作。",
    invalid_json: "提交的数据格式有误。",
    invalid_argument: "输入内容有误，请检查后重新提交。",
    payload_too_large: "提交内容过长，请精简后重试。",
    rate_limited: "请求过于频繁，请稍后重试。",
    service_unavailable: "后端服务暂不可用，请稍后重试。",
    timeout: "请求超时，请稍后重试。",
  };
  return Object.hasOwn(labels, error.code) ? labels[error.code] : error.message;
}

function loginExpired(view) {
  rememberReturnTo(view.hash, view.session.principal.subject);
  clearSession();
  navigate("#/login", true);
  notice("action", "登录已过期，请重新登录。", "warning");
}

function applyTask(view, task) {
  const previous = view.task;
  view.task = task;
  if (task.status === "failed" && previous && previous.status !== "failed") {
    view.failedStage = taskStates[previous.status]?.[1];
  }
  if (task.status !== previous?.status && task.status !== "clarifying_answered") view.advancingAt = 0;
  view.progressAt = Math.max(view.progressAt, Date.parse(task.updated_at) || 0);
  if (!previous) {
    app.querySelector("#task-loading").hidden = true;
    app.querySelector("#task-content").hidden = false;
    app.querySelector("#task-hero").innerHTML = `<canvas class="hero-art" width="1180" height="464" aria-hidden="true"></canvas>
      <div class="hero-copy"><div id="hero-status"></div><h1 id="task-title">任务详情</h1>
        <p id="task-requirement"></p>
        <div class="task-meta icon-small"><span>${icon("hash")} ${escapeHtml(task.id)}</span>
          <span class="meta-divider" aria-hidden="true"></span><span>${icon("calendar")} ${formatDate(task.created_at)}</span>
        </div>
      </div>`;
    window.drawIcons(app.querySelector("#task-hero"));
    window.drawHero(app.querySelector(".hero-art"));
  }
  if (task.requirement !== previous?.requirement) app.querySelector("#task-requirement").textContent = task.requirement;
  if (!previous || task.status !== previous.status || task.requirement !== previous.requirement) {
    app.querySelector("#hero-status").innerHTML = status(task.status);
    rememberTask(view.session.principal.subject, task);
    app.querySelector(".recent-list").innerHTML = recentLinks(view);
  }
  if (!previous || task.status !== previous.status ||
      JSON.stringify(task.questions) !== JSON.stringify(previous.questions)) {
    renderTaskControls(view);
  }
  if (!previous || task.status !== previous.status) renderSteps(view);
  updateActions(view);
}

function renderSteps(view) {
  const { status: state } = view.task;
  const failedPhase = view.failedPhase;
  const index = state === "failed" ? view.failedStage ?? Number(failedPhase === "discuss") : taskStates[state]?.[1] ?? 0;
  const steps = app.querySelector("#task-steps");
  steps.innerHTML = `<div class="section-heading"><h2>产出流程</h2></div>
    <ol class="steps">${stages.map((stage, i) => {
      const complete = state === "done" || i < index;
      const current = i === index && state !== "done";
      const caption = complete ? "已完成" : current ? taskStates[state]?.[0] ?? "进行中" : "待开始";
      return `<li class="step${complete ? " is-complete" : ""}"${current ? ' aria-current="step"' : ""}>
        <span class="step-mark">${icon(complete ? "check" : stage.icon)}</span>
        <span><span class="step-title">${stage.title}</span><span class="step-caption">${caption}</span></span></li>`;
    }).join("")}</ol>`;
  window.drawIcons(steps);
}

function renderTaskControls(view) {
  const task = view.task;
  const box = app.querySelector("#task-controls");
  const questions = task.questions ?? [];
  if (task.status === "clarifying") {
    box.innerHTML = `<section class="panel task-controls">
      <header class="panel-heading">${heading("list", "补充需求细节")}</header>
      <form id="answers-form">
        ${questions.length ? `<div class="form-fields">${questions.map((question, index) =>
          field(`answer-${index}`, question.text, { multiline: true, value: task.answers?.[question.text] })).join("")}</div>`
          : '<p class="empty-state">没有需要补充的问题。提交空回答即可进入下一步。</p>'}
        <footer class="panel-footer clarify-actions">
          ${questions.length ? '<button class="button button-secondary" type="submit" data-request value="skip">跳过</button>' : ""}
          <button class="button button-primary" type="submit" data-request>提交回答</button>
        </footer>
      </form>
    </section>`;
  } else if (task.status === "failed") {
    box.innerHTML = `<p class="notice error" role="alert">任务执行失败。${task.error ? ` ${escapeHtml(task.error)}` : ""} 详情见执行记录。</p>`;
  } else {
    box.innerHTML = `<div class="panel task-controls control-bar" hidden>
      <p class="muted"></p>
      <button class="button button-primary" type="button" data-action="advance" data-request>开始讨论</button>
    </div>`;
  }
  window.drawIcons(box);
}

function updateActions(view) {
  const disabled = view.busy || view.actionRetryAt > Date.now();
  for (const button of app.querySelectorAll("[data-request]")) button.disabled = disabled;
  const bar = app.querySelector(".control-bar");
  if (!bar) return;
  const taskStatus = view.task.status;
  const waiting = view.advancingAt && Date.now() - view.advancingAt < stallTimeout;
  const canRecover = ["created", "discussing", "summarizing"].includes(taskStatus)
    && view.progressAt && Date.now() - view.progressAt >= stallTimeout;
  bar.hidden = taskStatus !== "clarifying_answered" && !canRecover;
  const button = bar.querySelector("button");
  button.disabled = disabled || Boolean(waiting);
  button.textContent = waiting ? "正在等待后端开始…" : canRecover || view.advancingAt ? "尝试恢复" : "开始讨论";
  bar.querySelector("p").textContent = canRecover || (view.advancingAt && !waiting)
    ? "任务长时间没有更新，可以尝试恢复执行。"
    : "澄清已提交，可以推进到方案讨论。";
}

function appendMessages(view, page) {
  const list = app.querySelector("#messages");
  const messages = [...page.messages].sort((left, right) => Date.parse(left.created_at) - Date.parse(right.created_at));
  for (const message of messages) {
    if (view.messageIds.has(message.id)) continue;
    view.messageIds.add(message.id);
    const time = Date.parse(message.created_at) || 0;
    view.progressAt = Math.max(view.progressAt, time);
    const [name, symbol, color] = Object.hasOwn(agents, message.agent)
      ? agents[message.agent] : [message.agent || (message.role === "user" ? "用户" : "系统"), "message", "orchestrator"];
    const kind = Object.hasOwn(kinds, message.kind) ? kinds[message.kind] : message.kind;
    const row = document.createElement("article");
    row.className = "message";
    row.dataset.time = time;
    row.innerHTML = `<span class="agent-avatar ${color}">${icon(symbol)}</span>
      <div><div class="message-meta"><strong>${escapeHtml(name)}</strong>
      <span class="message-type" data-kind="${escapeHtml(message.kind)}">${escapeHtml(kind)}</span>
      <time datetime="${escapeHtml(message.created_at)}">${formatDate(message.created_at)}</time></div>
      <p>${escapeHtml(message.content)}</p></div>`;
    let previous = list.lastElementChild;
    while (previous && Number(previous.dataset.time) > time) previous = previous.previousElementSibling;
    if (previous) previous.after(row);
    else list.prepend(row);
    window.drawIcons(row);
  }
  app.querySelector("#messages-empty").hidden = view.messageIds.size > 0;
  if (page.next_cursor) view.cursor = page.next_cursor;
}

function applyRuns(view, { runs }) {
  const key = JSON.stringify(runs);
  if (key === view.runsKey) return;
  view.runsKey = key;
  const failedPhase = runs.findLast((run) => run.status === "failed")?.phase;
  if (view.task.status === "failed" && view.failedPhase !== failedPhase) {
    view.failedPhase = failedPhase;
    renderSteps(view);
  }
  app.querySelector("#runs").innerHTML = runs.map((run) => {
    view.progressAt = Math.max(view.progressAt, Date.parse(run.started_at) || 0, Date.parse(run.finished_at) || 0);
    const phase = run.phase === "clarify" ? "需求澄清" : run.phase === "discuss" ? "方案讨论" : run.phase;
    const round = run.round > 0 ? `第 ${run.round}${run.rounds > 0 ? ` / ${run.rounds}` : ""} 轮` : "";
    const label = Object.hasOwn(runStates, run.status) ? runStates[run.status] : run.status;
    return `<div class="run-item"><div><strong>${escapeHtml(phase)} ${escapeHtml(round)}</strong>
      <span class="run-state" data-status="${escapeHtml(run.status)}">${escapeHtml(label)}</span></div>
      <small>${formatDate(run.started_at)}${run.finished_at ? ` 至 ${formatDate(run.finished_at)}` : ""}</small>
      ${run.error_code || run.error_message ? `<p class="run-error">${escapeHtml(run.error_code)} ${escapeHtml(run.error_message)}</p>` : ""}
    </div>`;
  }).join("") || '<p class="muted">暂无执行记录。</p>';
}

async function showDocument(view, result) {
  if (view.documentState) return;
  const panel = app.querySelector("#task-document");
  panel.hidden = false;
  if (!result) {
    view.documentState = "missing";
    panel.innerHTML = '<div class="empty-state">没有找到已生成的文档。 <button class="button button-secondary" type="button" data-action="refresh">重新查询</button></div>';
    return;
  }
  view.documentState = "ready";
  panel.innerHTML = `<header class="panel-heading">${heading("book", result.title || "产品设计文档")}
      <button class="button button-primary icon-small" type="button" data-action="download" data-request>
        ${icon("download")} 下载 Markdown
      </button>
    </header>
    <article class="markdown" aria-label="文档内容"><p>正在渲染文档…</p></article>`;
  window.drawIcons(panel);
  updateActions(view);
  const container = panel.querySelector(".markdown");
  try {
    const { renderMarkdown } = await import("./document-preview.js");
    if (container.isConnected) await renderMarkdown(container, result.markdown);
  } catch {
    const source = document.createElement("pre");
    source.textContent = result.markdown;
    container.replaceChildren(source);
    container.insertAdjacentHTML("afterbegin", "<p>Markdown 预览加载失败，以下为文档原文。</p>");
  }
}

function stopPoll(view) {
  clearTimeout(view.pollTimer);
  view.pollTimer = null;
  view.pollController?.abort();
  view.pollController = null;
}

function queuePoll(view, delay = 0) {
  if (!isCurrent(view) || view.busy || view.pollController || view.pollFinished || document.hidden) return;
  clearTimeout(view.pollTimer);
  view.pollTimer = setTimeout(() => poll(view), Math.max(delay, view.pollAfter - Date.now()));
}

function markMissing(view) {
  view.pollFinished = true;
  forgetTask(view.session.principal.subject, view.id);
  app.querySelector(".recent-list").innerHTML = recentLinks(view);
  app.querySelector("#task-loading").hidden = true;
  app.querySelector("#task-content").hidden = true;
  app.querySelector("#task-missing").hidden = false;
  notice("poll", "");
  notice("action", "");
}

async function poll(view) {
  view.pollTimer = null;
  if (!isCurrent(view) || view.busy || view.pollController || document.hidden) return;
  const controller = new AbortController();
  view.pollController = controller;
  const options = { signal: controller.signal, token: view.session.token };
  const canUpdate = () => isCurrent(view) && !controller.signal.aborted;
  let delay = 5000;
  try {
    const task = await api.task(view.id, options);
    if (!canUpdate()) return;
    applyTask(view, task);
    const needsDocument = task.status === "done" && !view.documentState;
    const [messages, runs, result] = await Promise.all([
      api.messages(view.id, view.cursor, options),
      api.runs(view.id, options),
      needsDocument ? api.document(view.id, options).catch((error) => {
        if (error.code === "document_not_found") return null;
        throw error;
      }) : null,
    ]);
    if (!canUpdate()) return;
    appendMessages(view, messages);
    applyRuns(view, runs);
    if (needsDocument) void showDocument(view, result);
    view.pollFailures = 0;
    view.pollAfter = 0;
    view.pollFinished = task.status === "done" || task.status === "failed";
    delay = task.status === "discussing" || task.status === "summarizing" || view.advancingAt ? 2000 : 5000;
    notice("poll", "");
    if (view.refreshingAfterConflict) {
      view.refreshingAfterConflict = false;
      notice("action", "");
    }
    updateActions(view);
  } catch (error) {
    if (!canUpdate()) return;
    if (error.status === 401) {
      loginExpired(view);
    } else if (error.code === "task_not_found") {
      markMissing(view);
    } else if (error.status === 0 || error.status === 409 || error.status === 429 || error.status >= 500) {
      const backoff = Math.min(1000 * 2 ** ++view.pollFailures, 15000);
      delay = Math.max(backoff, error.retryAfter);
      view.pollAfter = Date.now() + delay;
      const message = error.status === 409 ? "文档尚未就绪，正在重新查询任务状态。" :
        error.status === 0 ? "网络异常，正在重试…" : `${errorLabel(error)} 正在重试…`;
      notice("poll", message, "warning");
    } else {
      view.pollFinished = true;
      app.querySelector("#task-loading").hidden = true;
      notice("poll", errorLabel(error), "error", true);
    }
  } finally {
    controller.abort();
    if (view.pollController === controller) {
      view.pollController = null;
      queuePoll(view, delay);
    }
  }
}

async function runAction(view, pending, execute) {
  if (!isCurrent(view) || view.busy || view.actionRetryAt > Date.now()) return;
  view.busy = true;
  view.refreshingAfterConflict = false;
  stopPoll(view);
  notice("action", pending);
  updateActions(view);
  try {
    await execute({ token: view.session?.token, signal: view.controller.signal });
    if (isCurrent(view)) notice("action", "");
  } catch (error) {
    if (!isCurrent(view)) return;
    if (error.status === 401 && view.session) {
      loginExpired(view);
    } else if (error.code === "task_not_found" && view.page === "task") {
      markMissing(view);
    } else if (error.status === 409 && view.page === "task") {
      view.pollFinished = false;
      view.refreshingAfterConflict = true;
      notice("action", "任务状态已变化，正在重新查询。", "warning");
    } else if (error.status === 429) {
      const wait = error.retryAfter || 5000;
      view.actionRetryAt = Date.now() + wait;
      notice("action", `请求过于频繁，请在 ${Math.ceil(wait / 1000)} 秒后重试。`, "warning");
      view.actionTimer = setTimeout(() => {
        if (isCurrent(view)) {
          notice("action", "");
          updateActions(view);
        }
      }, wait);
    } else if (view.page === "register" && Object.hasOwn(registrationErrors, error.code)) {
      notice("action", "");
      const [name, message] = registrationErrors[error.code];
      showRegistrationFieldError(app.querySelector("#register-form"), name, message);
    } else {
      notice("action", errorLabel(error), "error");
    }
  } finally {
    if (isCurrent(view)) {
      view.busy = false;
      updateActions(view);
      if (view.page === "task") queuePoll(view);
    }
  }
}

function formValue(data, name) {
  return String(data.get(name) || "").trim();
}

function showRegistrationFieldError(form, name, message) {
  const input = form.elements.namedItem(name);
  const error = form.querySelector(`#${name}-error`);
  error.textContent = message;
  error.hidden = !message;
  if (message) {
    input.setAttribute("aria-invalid", "true");
    input.focus();
  } else {
    input.removeAttribute("aria-invalid");
  }
}

app.addEventListener("input", ({ target }) => {
  if (target.form?.id === "register-form" && target.hasAttribute("aria-invalid")) {
    showRegistrationFieldError(target.form, target.name, "");
  }
});

app.addEventListener("submit", (event) => {
  event.preventDefault();
  const view = active;
  const data = new FormData(event.target);
  switch (event.target.id) {
    case "login-form":
      void runAction(view, "正在登录…", async ({ signal }) => {
        const result = await api.login({ email: formValue(data, "email"), password: data.get("password") }, signal);
        if (!isCurrent(view)) return;
        if (!result.token || !result.principal?.subject) throw new Error("登录响应缺少会话信息。");
        saveSession(result);
        const target = consumeReturnTo(result.principal.subject);
        navigate(routeFor(target) ? target : defaultHash(result), true);
      });
      break;
    case "register-form": {
      if (!isCurrent(view) || view.busy || view.actionRetryAt > Date.now()) return;
      const form = event.target;
      for (const input of form.querySelectorAll("[aria-invalid]")) {
        showRegistrationFieldError(form, input.name, "");
      }
      notice("action", "");
      const name = formValue(data, "name");
      const email = formValue(data, "email");
      const password = String(data.get("password") ?? "");
      const passwordBytes = new TextEncoder().encode(password).length;
      if (!name || [...name].length > 64) {
        showRegistrationFieldError(form, ...registrationErrors.invalid_name);
        return;
      }
      if (passwordBytes < 8 || passwordBytes > 72) {
        showRegistrationFieldError(form, ...registrationErrors.weak_password);
        return;
      }
      if (password !== data.get("confirm_password")) {
        showRegistrationFieldError(form, "confirm_password", "两次输入的密码不一致。");
        return;
      }
      void runAction(view, "正在注册…", async ({ signal }) => {
        const account = await api.register({ email, password, name }, signal);
        if (!isCurrent(view)) return;
        navigate("#/login", true);
        app.querySelector("#login-form #email").value = account?.email || email;
        notice("action", "注册成功，请登录。");
      });
      break;
    }
    case "create-form": {
      const requirement = formValue(data, "requirement");
      if (!requirement) {
        notice("action", "请输入产品诉求。", "error");
        return;
      }
      const constraints = {
        backend_language: formValue(data, "backend_language"),
        database: formValue(data, "database"),
        notes: formValue(data, "notes").split(/\r?\n/).map((line) => line.trim()).filter(Boolean),
      };
      void runAction(view, "正在创建任务和生成澄清问题，通常需要几十秒…", async (options) => {
        const task = await api.createTask({ requirement, constraints, roles: [] }, options);
        if (!isCurrent(view)) return;
        rememberTask(view.session.principal.subject, task);
        navigate(taskHash(task.id));
      });
      break;
    }
    case "answers-form": {
      const skip = event.submitter?.value === "skip";
      const questions = view.task.questions ?? [];
      const entries = skip ? [] : questions.map((q, i) => [q.text, formValue(data, `answer-${i}`)]).filter(([, answer]) => answer);
      if (!skip && questions.length && !entries.length) {
        notice("action", "请至少回答一个问题，或选择跳过。", "error");
        return;
      }
      void runAction(view, "正在提交回答…", async (options) => {
        const task = await api.answers(view.id, Object.fromEntries(entries), options);
        if (isCurrent(view)) applyTask(view, task);
      });
      break;
    }
  }
});

async function startAdvance(view, options) {
  try {
    const task = await api.advance(view.id, options);
    if (!isCurrent(view)) return;
    view.advancingAt = Date.now();
    applyTask(view, task);
    view.pollFinished = false;
  } catch (error) {
    if (isCurrent(view) && error.status === 409) view.advancingAt = Date.now();
    throw error;
  }
}

async function downloadDocument(view, options) {
  const { blob, name } = await api.export(view.id, options);
  if (!isCurrent(view)) return;
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = name || `task-${view.id}.md`;
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function setMenu(open) {
  app.querySelector(".sidebar")?.classList.toggle("is-open", open);
  app.querySelector(".mobile-overlay")?.classList.toggle("is-open", open);
  app.querySelector(".mobile-menu")?.setAttribute("aria-expanded", String(open));
}

app.addEventListener("click", (event) => {
  const view = active;
  switch (event.target.closest("[data-action]")?.dataset.action) {
    case "logout":
      consumeReturnTo(view.session.principal.subject);
      clearSession();
      navigate("#/login", true);
      break;
    case "advance":
      void runAction(view, "正在请求推进任务…", (options) => startAdvance(view, options));
      break;
    case "download":
      void runAction(view, "正在下载 Markdown…", (options) => downloadDocument(view, options));
      break;
    case "refresh":
      view.pollFinished = false;
      if (view.documentState === "missing") view.documentState = "";
      notice("poll", "正在重新查询任务…");
      queuePoll(view);
      break;
    case "menu":
      setMenu(!app.querySelector(".sidebar").classList.contains("is-open"));
      break;
    default:
      if (event.target.closest("a")) setMenu(false);
  }
});

document.querySelector(".skip-link").addEventListener("click", (event) => {
  event.preventDefault();
  app.querySelector("#main")?.focus();
});
document.addEventListener("keydown", (event) => {
  if (event.key === "Escape" && app.querySelector(".sidebar.is-open")) {
    setMenu(false);
    app.querySelector(".mobile-menu").focus();
  }
});
document.addEventListener("visibilitychange", () => {
  if (active?.page !== "task") return;
  if (document.hidden) stopPoll(active);
  else queuePoll(active);
});
window.addEventListener("hashchange", openRoute);
openRoute();
