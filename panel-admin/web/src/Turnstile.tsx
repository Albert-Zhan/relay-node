import { useEffect, useRef, useState } from "react";
type TurnstileAPI = {
  render: (el: HTMLElement, options: Record<string, unknown>) => string;
  remove: (id: string) => void;
};
declare global {
  interface Window {
    turnstile?: TurnstileAPI;
  }
}
let loading: Promise<void> | null = null;
function load() {
  if (window.turnstile) return Promise.resolve();
  if (!loading)
    loading = new Promise((resolve, reject) => {
      const script = document.createElement("script");
      script.src =
        "https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit";
      script.async = true;
      script.onload = () => resolve();
      script.onerror = () => {
        script.remove();
        loading = null;
        reject(new Error("人机验证加载失败，请刷新重试"));
      };
      document.head.append(script);
    });
  return loading;
}
export function Turnstile({
  siteKey,
  change,
  revision = 0,
}: {
  siteKey: string;
  change: (token: string) => void;
  revision?: number;
}) {
  const ref = useRef<HTMLDivElement>(null),
    callback = useRef(change),
    [error, setError] = useState("");
  callback.current = change;
  useEffect(() => {
    let live = true,
      id: string | undefined;
    setError("");
    callback.current("");
    load()
      .then(() => {
        if (!live || !ref.current || !window.turnstile) return;
        id = window.turnstile.render(ref.current, {
          sitekey: siteKey,
          action: "register",
          size: "flexible",
          callback: (token: string) => callback.current(token),
          "expired-callback": () => callback.current(""),
          "error-callback": () => {
            callback.current("");
            setError("人机验证暂时失败，请稍后重试");
          },
        });
      })
      .catch((e) => {
        if (live) setError(e.message);
      });
    return () => {
      live = false;
      if (id) window.turnstile?.remove(id);
    };
  }, [siteKey, revision]);
  return (
    <div>
      <div ref={ref} />
      {error && (
        <p className="error-box" role="alert">
          {error}
        </p>
      )}
    </div>
  );
}
