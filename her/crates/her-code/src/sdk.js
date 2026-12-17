// 脚本里能用的只有这些。没有文件、网络和定时器；工具调用走宿主。
const tools = new Proxy({}, {
  get(_target, name) {
    if (typeof name !== "string" || name === "then" || name === "toJSON") return undefined;
    return (args) => hostCall("tool", { name, arguments: args == null ? {} : args });
  },
});

function text(value) {
  const s = typeof value === "string" ? value : JSON.stringify(value);
  __her_write(String(s));
}

function searchTools(query, limit) {
  return hostCall("search", { query: query == null ? "" : String(query), limit: limit == null ? 20 : limit });
}

function describeTool(name) {
  return hostCall("describe", { name: String(name) });
}

async function hostCall(method, params) {
  const raw = await __her_call(method, JSON.stringify(params == null ? {} : params));
  const msg = JSON.parse(raw);
  if (msg.error) {
    const err = new Error(msg.error.message || "tool failed");
    err.hostError = msg.error;
    throw err;
  }
  return msg.result;
}
