const sessionKey = "mp_session";
const returnKey = "mp_return_to";
const historyKey = (subject) => `mp_tasks_${subject}`;

function read(storage, key, fallback = null) {
  try {
    return JSON.parse(storage.getItem(key)) ?? fallback;
  } catch {
    return fallback;
  }
}

export function getSession() {
  const session = read(localStorage, sessionKey);
  return session?.token && session?.principal?.subject ? session : null;
}

export function saveSession(session) {
  localStorage.setItem(sessionKey, JSON.stringify(session));
}

export function clearSession() {
  localStorage.removeItem(sessionKey);
}

export function rememberReturnTo(hash, subject) {
  sessionStorage.setItem(returnKey, JSON.stringify({ hash, subject }));
}

export function consumeReturnTo(subject) {
  const target = read(sessionStorage, returnKey);
  sessionStorage.removeItem(returnKey);
  if (target && (!target.subject || target.subject === subject)) return target.hash;
  return null;
}

export function getRecentTasks(subject) {
  return read(localStorage, historyKey(subject), []);
}

export function rememberTask(subject, task) {
  const { id, requirement, status, created_at } = task;
  const others = getRecentTasks(subject).filter((entry) => entry.id !== id);
  localStorage.setItem(historyKey(subject), JSON.stringify([{ id, requirement, status, created_at }, ...others].slice(0, 5)));
}

export function forgetTask(subject, id) {
  const remaining = getRecentTasks(subject).filter((task) => task.id !== id);
  localStorage.setItem(historyKey(subject), JSON.stringify(remaining));
}
