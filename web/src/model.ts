export type Mode = "latency" | "full" | "download" | "upload";
export type NodeInfo = {
  id: string;
  name: string;
  carrier: string;
  province: string;
  city: string;
  host_ip: string;
  port: string;
};
export type Device = {
  id: string;
  name: string;
  host: string;
  version: string;
  node: string;
  mode: Mode;
  daily: boolean;
  minute: number;
  window: number;
  group: string;
  seen: number;
  wan: string;
  bandwidth: boolean;
  lastDay: string;
};
export type Task = {
  id: string;
  device: string;
  node: string;
  state: string;
  mode: Mode;
  source: string;
  created: number;
  started: number;
  finished: number;
  rtt?: number;
  jitter?: number;
  loss?: number;
  down?: number;
  up?: number;
  bytes?: number;
  error?: string;
};
export type Snapshot = {
  now: number;
  devices: Device[];
  active: Task[];
  parallel: number;
  last: Record<string, Task>;
  version: string;
};
export const modes: Record<Mode, string> = {
  latency: "TCP 时延",
  full: "完整测速",
  download: "仅下载",
  upload: "仅上传",
};
export const states: Record<string, string> = {
  queued: "排队中",
  running: "测试中",
  done: "已完成",
  failed: "失败",
  timeout: "超时",
  stopping: "停止中",
  cancelled: "已取消",
  expired: "已过期",
};
export const sources: Record<string, string> = {
  daily: "每日",
  web: "网页",
  luci: "LuCI",
  offline: "离线单测",
};
export const clock = (m: number) =>
  [Math.floor(m / 60), m % 60].map((n) => String(n).padStart(2, "0")).join(":");
export const minute = (s: string) => {
  const [h, m] = s.split(":").map(Number);
  return h * 60 + m;
};
export const time = (ts: number) =>
  ts
    ? new Date((ts + 28800) * 1000).toISOString().slice(5, 19).replace("T", " ")
    : "—";
export const fmt = (n?: number) =>
  n == null ? "—" : Number(n.toFixed(2)).toString();
export async function api<T>(path: string, body?: unknown): Promise<T> {
  const res = await fetch("/api/v1/" + path, {
    method: body ? "POST" : "GET",
    body: body ? JSON.stringify(body) : undefined,
    headers: body ? { "Content-Type": "application/json" } : {},
    signal: AbortSignal.timeout(8000),
  });
  const data = await res.json();
  if (!res.ok) throw Error(data.error || "请求失败");
  return data;
}
