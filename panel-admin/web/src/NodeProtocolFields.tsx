import { Field } from "./FormField";
import type { Settings } from "./api";

export function NodeProtocolFields({
  protocol,
  settings: s,
  change,
}: {
  protocol: string;
  settings: Settings;
  change: (key: keyof Settings, value: unknown) => void;
}) {
  const vless = protocol === "vless";
  const reality = s.reality ?? {
    target: "",
    server_names: [],
    short_ids: [],
    private_key: "",
    fingerprint: "chrome",
  };
  const updateReality = (key: string, value: unknown) =>
    change("reality", { ...reality, [key]: value });
  function changeTransport(value: string) {
    change("transport", value);
    if (value !== "tcp" && !s.vless_encryption) change("flow", "");
  }
  function changeSecurity(value: string) {
    change("security", value);
    if (value === "none" && !s.vless_encryption) change("flow", "");
    if (value === "reality" && s.transport === "tcp" && !s.flow)
      change("flow", "xtls-rprx-vision");
  }
  if (protocol === "ss2022")
    return (
      <div className="form-grid">
        <Field label="加密方法">
          <select
            value={s.method}
            onChange={(e) => change("method", e.target.value)}
          >
            <option value="2022-blake3-aes-128-gcm">AES-128-GCM</option>
            <option value="2022-blake3-aes-256-gcm">AES-256-GCM</option>
          </select>
        </Field>
        <Field
          label="服务器密钥"
          hint="留空自动生成；更换方法时需使用匹配长度的密钥"
        >
          <input
            type="password"
            value={s.server_key || ""}
            onChange={(e) => change("server_key", e.target.value)}
            autoComplete="off"
            placeholder="自动生成"
          />
        </Field>
        <label className="check-row">
          <input
            type="checkbox"
            checked={s.udp}
            onChange={(e) => change("udp", e.target.checked)}
          />
          允许 UDP 转发
        </label>
      </div>
    );
  return (
    <>
      <div className="form-grid">
        <Field
          label="传输方式"
          hint={
            s.security === "reality"
              ? "REALITY 可搭配 TCP/RAW、gRPC、XHTTP。"
              : undefined
          }
        >
          <select
            value={s.transport}
            onChange={(e) => changeTransport(e.target.value)}
          >
            <option value="tcp">TCP / RAW</option>
            <option value="ws" disabled={s.security === "reality"}>
              WebSocket
            </option>
            <option value="grpc">gRPC</option>
            <option value="httpupgrade" disabled={s.security === "reality"}>
              HTTPUpgrade
            </option>
            <option value="xhttp">XHTTP</option>
          </select>
        </Field>
        <Field label="传输加密">
          <select
            disabled={protocol === "trojan"}
            value={protocol === "trojan" ? "tls" : s.security}
            onChange={(e) => changeSecurity(e.target.value)}
          >
            <option value="none">不使用 TLS</option>
            <option value="tls">TLS</option>
            {vless && (
              <option
                value="reality"
                disabled={s.transport === "ws" || s.transport === "httpupgrade"}
              >
                REALITY
              </option>
            )}
          </select>
        </Field>
        <Field
          label="SNI / Host"
          hint={
            s.security === "reality"
              ? "客户端使用的 SNI，须在允许列表内。"
              : undefined
          }
        >
          <input
            required={s.security === "reality"}
            value={s.server_name}
            onChange={(e) => change("server_name", e.target.value)}
            placeholder="node.example.com"
          />
        </Field>
        {s.transport === "grpc" ? (
          <Field label="gRPC 服务名">
            <input
              value={s.service_name}
              onChange={(e) => change("service_name", e.target.value)}
              placeholder="grpc"
            />
          </Field>
        ) : s.transport !== "tcp" ? (
          <Field label="请求路径">
            <input
              value={s.path}
              onChange={(e) => change("path", e.target.value)}
              placeholder="/ray"
            />
          </Field>
        ) : null}
        {s.transport === "xhttp" && (
          <Field label="XHTTP 模式">
            <select
              value={s.xhttp_mode || "auto"}
              onChange={(e) => change("xhttp_mode", e.target.value)}
            >
              {["auto", "packet-up", "stream-up", "stream-one"].map((v) => (
                <option key={v} value={v}>
                  {v}
                </option>
              ))}
            </select>
          </Field>
        )}
        {vless && (
          <Field
            label="Flow"
            hint="普通 Vision 使用 TCP/RAW + TLS/REALITY；其他传输需启用 VLESS Encryption。"
          >
            <select
              value={s.flow || ""}
              onChange={(e) => change("flow", e.target.value)}
            >
              <option value="">无</option>
              <option
                value="xtls-rprx-vision"
                disabled={
                  !s.vless_encryption &&
                  (s.transport !== "tcp" || s.security === "none")
                }
              >
                xtls-rprx-vision
              </option>
            </select>
          </Field>
        )}
      </div>
      {vless && s.flow === "xtls-rprx-vision" && (
        <label className="check-row">
          <input
            type="checkbox"
            checked={s.allow_udp443 || false}
            onChange={(e) => change("allow_udp443", e.target.checked)}
          />
          允许客户端 UDP 443（Vision UDP443 变体）
        </label>
      )}
      {s.security === "reality" && vless && (
        <div className="form-section">
          <h3>REALITY</h3>
          <Field
            label="REALITY 目标"
            hint="节点可访问的 TLS 1.3 目标，填写 域名:端口 或 [IPv6]:端口。"
          >
            <input
              required
              value={reality.target}
              onChange={(e) => updateReality("target", e.target.value)}
              placeholder="target.example.com:443"
            />
          </Field>
          <details className="protocol-advanced">
            <summary>密钥与高级设置（留空自动生成）</summary>
            <div className="form-grid">
              <Field label="允许的 SNI" hint="每行一个域名；留空使用上方 SNI。">
                <textarea
                  value={reality.server_names.join("\n")}
                  onChange={(e) =>
                    updateReality("server_names", e.target.value.split(/[\n,]/))
                  }
                  rows={2}
                />
              </Field>
              <Field
                label="Short ID"
                hint="每行一个，2–16 位偶数长度十六进制；留空自动生成。"
              >
                <textarea
                  value={reality.short_ids.join("\n")}
                  onChange={(e) =>
                    updateReality("short_ids", e.target.value.split(/[\n,]/))
                  }
                  rows={2}
                />
              </Field>
              <Field
                label="REALITY 私钥"
                hint="留空自动生成 X25519 密钥；编辑时清空会轮换。"
              >
                <input
                  type="password"
                  value={reality.private_key || ""}
                  onChange={(e) => updateReality("private_key", e.target.value)}
                  autoComplete="off"
                />
              </Field>
              <Field label="客户端指纹">
                <select
                  value={reality.fingerprint}
                  onChange={(e) => updateReality("fingerprint", e.target.value)}
                >
                  {["chrome", "firefox", "safari", "edge", "ios"].map((v) => (
                    <option key={v} value={v}>
                      {v}
                    </option>
                  ))}
                </select>
              </Field>
              {reality.public_key && (
                <Field label="REALITY 公钥" hint="根据私钥计算，保存后更新。">
                  <input readOnly value={reality.public_key} />
                </Field>
              )}
            </div>
          </details>
          <p className="notice">
            REALITY 不需要本地 TLS
            证书。私钥仅保存在面板和节点，导出的客户端只包含公钥。
          </p>
        </div>
      )}
      {vless && (
        <div className="form-section">
          <label className="check-row">
            <input
              type="checkbox"
              checked={s.vless_encryption || false}
              onChange={(e) => {
                change("vless_encryption", e.target.checked);
                if (
                  !e.target.checked &&
                  (s.transport !== "tcp" || s.security === "none")
                )
                  change("flow", "");
              }}
            />
            启用 VLESS Encryption（ML-KEM-768）
          </label>
          <p className="subtle">
            额外的 VLESS 协议加密，可与 TLS / REALITY 叠加；双方均需支持该功能的
            Xray 内核。
          </p>
          {s.vless_encryption && (
            <details className="protocol-advanced">
              <summary>VLESS Encryption 私钥（留空自动生成）</summary>
              <Field
                label="VLESS Encryption seed"
                hint="Base64URL 编码的 64 字节 seed。清空后保存会轮换密钥，需重新导出客户端配置。"
              >
                <input
                  type="password"
                  autoComplete="off"
                  value={s.vless_private_key || ""}
                  onChange={(e) => change("vless_private_key", e.target.value)}
                />
              </Field>
            </details>
          )}
        </div>
      )}
      {(protocol === "trojan" || s.security === "tls") && (
        <p className="notice">
          请在节点侧准备证书，默认路径为配置目录下
          certs/&lt;NodeID&gt;/fullchain.pem 与 privkey.pem。
        </p>
      )}
    </>
  );
}
