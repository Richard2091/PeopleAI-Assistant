export type Action =
  | "boot"
  | "info"
  | "choose"
  | "install"
  | "open"
  | "status"
  | "profile"
  | "licenses"
  | "cancel"
  | "accept"
  | "apply"
  | "update"
  | "restore"
  | "zh"
  | "test"
  | "check";
export interface Status {
  id: string;
  suffix: string;
  configured: boolean;
  problem: string;
}
interface Replies {
  boot: { version: string; setup: boolean; platform: string };
  status: Status;
  profile: { model: string };
  licenses: { text: string };
}
type Reply<A extends Action> = A extends keyof Replies
  ? Replies[A]
  : A extends "info" | "choose" | "install" | "open"
    ? { path: string; old: string; version: string; problem?: string }
    : { message: string; error: boolean };
declare global {
  interface Window {
    go?: {
      main: {
        Desktop: {
          Call: (
            action: string,
            key: string,
            model: string,
            id: string,
          ) => Promise<unknown>;
        };
      };
    };
    runtime?: {
      WindowMinimise(): void;
      WindowToggleMaximise(): void;
      WindowIsMaximised(): Promise<boolean>;
      Quit(): void;
    };
  }
}
const token = location.hash.slice(1);
if (token) history.replaceState(null, "", "/");
export async function call<A extends Action>(
  action: A,
  key = "",
  model = "",
  id = "",
): Promise<Reply<A>> {
  if (window.go?.main?.Desktop)
    return (await window.go.main.Desktop.Call(
      action,
      key,
      model,
      id,
    )) as Reply<A>;
  if (!token) throw Error("桌面服务尚未就绪");
  const r = await fetch("/do", {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-Assistant": token },
    body: JSON.stringify({ action, key, model, id }),
  });
  if (!r.ok) throw Error("无法完成操作，请重试。");
  return r.json();
}
