import type { JavaConsolePolicy } from "../../api/generated.ts";

const namePattern = /^[a-z][a-z0-9_-]*$/;

export function parseConsoleNames(raw: string, white: boolean) {
  const items = raw
    .toLowerCase()
    .split(/[,，、\n]+/)
    .map((x) => x.trim())
    .filter(Boolean);
  let error = "";
  if ((raw.trim() && !items.length) || items.some((x) => !namePattern.test(x)))
    error = "仅填写命令名，例如 thread。多条请用逗号分隔。";
  if (white && items.includes("all")) error = "ALL 仅用于黑名单，白名单请填写具体命令名。";
  return { items: items.map((x) => (x === "all" ? "ALL" : x)), error };
}

function validLine(input: string) {
  if (new TextEncoder().encode(input).length > 2048) return false;
  let quote = "",
    escaped = false;
  for (const ch of input) {
    const code = ch.charCodeAt(0);
    if ((code < 32 && code !== 9) || (code >= 127 && code <= 159) || code === 8232 || code === 8233) return false;
    if (quote) {
      if (escaped) escaped = false;
      else if (ch === "\\") escaped = true;
      else if (ch === quote) quote = "";
    } else if (ch === "'" || ch === '"') quote = ch;
    else if (";|&><".includes(ch)) return false;
  }
  return !quote;
}

export function consoleDecision(input: string, p: JavaConsolePolicy) {
  const name = input.trim().split(/[ \t]/)[0]?.toLowerCase() ?? "";
  if (!name) return { ok: false, why: "等待输入", name, invalid: true };
  if (!namePattern.test(name) || name === "all" || !validLine(input))
    return { ok: false, why: "命令格式无效", name, invalid: true };
  if (p.whitelist.includes(name)) return { ok: true, why: "白名单放行", name };
  if (p.blacklist.includes("ALL")) return { ok: false, why: "黑名单 ALL", name };
  if (p.blacklist.includes(name)) return { ok: false, why: "命中黑名单", name };
  return { ok: true, why: "默认放行", name };
}

export function describePolicy(p: JavaConsolePolicy) {
  const count = p.blacklist.filter((k) => !p.whitelist.includes(k)).length;
  if (p.blacklist.includes("ALL"))
    return p.whitelist.length
      ? {
          name: "仅放行白名单",
          detail: `仅允许白名单中的 ${p.whitelist.length} 个命令，其余命令全部禁止。`,
          tone: "restrict",
        }
      : { name: "全部禁止", detail: "黑名单 ALL 已覆盖所有命令。可通过白名单单独放行。", tone: "deny" };
  if (count) return { name: "部分禁止", detail: `禁止 ${count} 个命令，其余命令默认放行。`, tone: "restrict" };
  return {
    name: "全部放行",
    detail: p.whitelist.length
      ? "白名单优先，其他未被禁止的命令也可执行。"
      : "黑白名单均为空，默认允许执行所有 Arthas 命令。",
    tone: "",
  };
}
