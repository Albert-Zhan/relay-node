import { useEffect, useState, type FormEvent } from "react";
import { api } from "./api";
import { Field } from "./FormField";

export type Certificate = {
  id: number;
  name: string;
  source: string;
  domains: string[];
  provider: string;
  email: string;
  staging: boolean;
  revision: number;
  fingerprint: string;
  not_after: string | null;
  renew_at: string | null;
  next_check_at: string;
  last_error: string;
  failures: number;
  nodes: {
    node_id: number;
    applied_revision: number;
    status: string;
    reported_at: string | null;
  }[];
};
const date = (value: string | null) =>
  value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "—";
const message = (e: unknown) => (e instanceof Error ? e.message : "操作失败");

export function Certificates({ revision }: { revision: number }) {
  const [items, setItems] = useState<Certificate[]>([]);
  const [error, setError] = useState("");
  const [edit, setEdit] = useState<Certificate | "new" | null>(null);
  const [refresh, setRefresh] = useState(0);
  useEffect(() => {
    let active = true;
    const load = () =>
      api<{ items: Certificate[] }>("/certificates")
        .then((v) => {
          if (active) {
            setItems(v.items);
            setError("");
          }
        })
        .catch((e) => {
          if (active) setError(message(e));
        });
    void load();
    const timer = setInterval(() => void load(), 15000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [revision, refresh]);
  async function action(cert: Certificate, remove = false) {
    if (
      remove &&
      !window.confirm(`删除证书「${cert.name}」？请先解除所有节点绑定。`)
    )
      return;
    try {
      await api(
        `/certificates/${cert.id}${remove ? "" : "/check"}`,
        remove ? "DELETE" : "POST",
      );
      setRefresh((v) => v + 1);
    } catch (e) {
      setError(message(e));
    }
  }
  return (
    <>
      {edit && (
        <CertificateForm
          key={edit === "new" ? "new" : edit.id}
          certificate={edit === "new" ? null : edit}
          close={() => setEdit(null)}
          saved={() => {
            setEdit(null);
            setRefresh((v) => v + 1);
          }}
        />
      )}
      <section className="card">
        <div className="table-tools">
          <span className="subtle">
            DNS 自动签发与续期在面板后台执行；上传证书需自行更新。
          </span>
          <button className="button primary" onClick={() => setEdit("new")}>
            新建证书
          </button>
        </div>
        {error && (
          <div role="alert" className="error-box">
            {error}
          </div>
        )}
        {!items.length ? (
          <div className="empty-state">
            <h3>还没有证书</h3>
            <p>
              创建证书后，在普通 TLS 节点中选择绑定。REALITY 与 SS2022
              无需证书。
            </p>
          </div>
        ) : (
          <div className="table-scroll">
            <table>
              <thead>
                <tr>
                  <th>名称 / 域名</th>
                  <th>来源 / 版本</th>
                  <th>有效期 / 续期</th>
                  <th>节点应用</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {items.map((cert) => (
                  <tr key={cert.id}>
                    <td>
                      <strong>{cert.name}</strong>
                      <div className="subtle">{cert.domains.join(", ")}</div>
                      {cert.last_error && (
                        <p className="danger-text">
                          {cert.last_error}（失败 {cert.failures} 次）
                        </p>
                      )}
                    </td>
                    <td>
                      {cert.source === "dns" ? cert.provider : "手动上传"}
                      <div className="subtle">
                        {cert.revision ? `版本 ${cert.revision}` : "等待签发"}
                        {cert.staging ? " · 测试 CA（客户端不信任）" : ""}
                      </div>
                    </td>
                    <td>
                      <div>
                        {cert.not_after &&
                        Date.parse(cert.not_after) < Date.now()
                          ? "已过期："
                          : "到期："}
                        {date(cert.not_after)}
                      </div>
                      <div className="subtle">
                        {cert.source === "dns"
                          ? `计划续期：${date(cert.renew_at)}`
                          : "上传模式不自动续期"}
                      </div>
                    </td>
                    <td>
                      {cert.nodes.length ? (
                        <details>
                          <summary>
                            {
                              cert.nodes.filter(
                                (n) =>
                                  n.status === "applied" &&
                                  n.applied_revision === cert.revision,
                              ).length
                            }{" "}
                            / {cert.nodes.length} 已应用
                          </summary>
                          {cert.nodes.map((n) => (
                            <div key={n.node_id} className="subtle">
                              节点 #{n.node_id} ·{" "}
                              {n.status === "applied"
                                ? `已应用 v${n.applied_revision}`
                                : n.status === "waiting"
                                  ? "等待证书"
                                  : "应用失败"}
                            </div>
                          ))}
                        </details>
                      ) : (
                        <span className="subtle">未绑定</span>
                      )}
                    </td>
                    <td>
                      <div className="row-actions">
                        <button
                          className="button small"
                          onClick={() => setEdit(cert)}
                        >
                          编辑证书
                        </button>
                        {cert.source === "dns" && (
                          <button
                            className="button small"
                            onClick={() => void action(cert)}
                          >
                            检查续期
                          </button>
                        )}
                        <button
                          className="button small danger-text"
                          onClick={() => void action(cert, true)}
                        >
                          删除证书
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </>
  );
}
function CertificateForm({
  certificate,
  close,
  saved,
}: {
  certificate: Certificate | null;
  close: () => void;
  saved: () => void;
}) {
  const [form, setForm] = useState({
    name: certificate?.name || "",
    domains: certificate?.domains.join("\n") || "",
    source: certificate?.source || "dns",
    provider: certificate?.provider || "cloudflare",
    email: certificate?.email || "",
    staging: certificate?.staging || false,
    credentials: "",
    fullchain: "",
    private_key: "",
  });
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const credentials = form.credentials.trim()
        ? JSON.parse(form.credentials)
        : {};
      await api(
        `/certificates${certificate ? `/${certificate.id}` : ""}`,
        certificate ? "PUT" : "POST",
        {
          ...form,
          domains: form.domains
            .split(/[\n,]/)
            .map((v) => v.trim())
            .filter(Boolean),
          provider: form.source === "dns" ? form.provider : "",
          email: form.source === "dns" ? form.email : "",
          staging: form.source === "dns" && form.staging,
          credentials,
        },
      );
      saved();
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="card certificate-editor">
      <form onSubmit={submit}>
        <div className="table-tools">
          <h2>{certificate ? `编辑证书 · ${certificate.name}` : "创建证书"}</h2>
          <button type="button" className="button" onClick={close}>
            取消编辑
          </button>
        </div>
        <div className="modal-body">
          {error && (
            <div role="alert" className="error-box">
              {error}
            </div>
          )}
          <div className="form-grid">
            <Field label="证书名称">
              <input
                required
                maxLength={100}
                value={form.name}
                onChange={(e) => setForm({ ...form, name: e.target.value })}
              />
            </Field>
            <Field label="证书来源">
              <select
                disabled={!!certificate}
                value={form.source}
                onChange={(e) => setForm({ ...form, source: e.target.value })}
              >
                <option value="dns">DNS 自动签发 / 续期</option>
                <option value="upload">上传证书 / 私钥</option>
              </select>
            </Field>
            <Field
              label="证书域名"
              hint="每行一个域名，可使用 *.example.com；创建后域名不可变"
            >
              <textarea
                required
                disabled={!!certificate}
                rows={3}
                placeholder="node.example.com"
                value={form.domains}
                onChange={(e) => setForm({ ...form, domains: e.target.value })}
              />
            </Field>
            {form.source === "dns" && (
              <>
                <Field label="DNS 服务商">
                  <select
                    disabled={!!certificate}
                    value={form.provider}
                    onChange={(e) =>
                      setForm({ ...form, provider: e.target.value })
                    }
                  >
                    <option value="cloudflare">Cloudflare</option>
                    <option value="alidns">阿里云 DNS</option>
                    <option value="dnspod">DNSPod</option>
                  </select>
                </Field>
                <Field label="ACME 邮箱">
                  <input
                    type="email"
                    required
                    disabled={!!certificate}
                    value={form.email}
                    onChange={(e) =>
                      setForm({ ...form, email: e.target.value })
                    }
                  />
                </Field>
                <Field label="CA 环境">
                  <select
                    disabled={!!certificate}
                    value={form.staging ? "staging" : "production"}
                    onChange={(e) =>
                      setForm({
                        ...form,
                        staging: e.target.value === "staging",
                      })
                    }
                  >
                    <option value="production">Let's Encrypt 正式 CA</option>
                    <option value="staging">测试 CA（不用于真实客户端）</option>
                  </select>
                </Field>
                <Field
                  label="DNS 凭据 JSON"
                  hint={
                    form.provider === "cloudflare"
                      ? '{"api_token":"...","zone_token":"..."}；zone_token 可省略'
                      : form.provider === "alidns"
                        ? '{"access_key":"...","secret_key":"..."}'
                        : '{"api_key":"ID,Token"}'
                  }
                >
                  <textarea
                    rows={4}
                    autoComplete="off"
                    required={!certificate}
                    placeholder={
                      certificate
                        ? "留空保留现有凭据；凭据不回显"
                        : "填写服务商 API 凭据"
                    }
                    value={form.credentials}
                    onChange={(e) =>
                      setForm({ ...form, credentials: e.target.value })
                    }
                  />
                </Field>
              </>
            )}
            {form.source === "upload" && (
              <>
                <Field
                  label="完整证书链 PEM"
                  hint={
                    certificate
                      ? "两个 PEM 都留空时保留原证书"
                      : "证书需有效且覆盖上面的所有域名"
                  }
                >
                  <textarea
                    rows={6}
                    required={!certificate}
                    value={form.fullchain}
                    onChange={(e) =>
                      setForm({ ...form, fullchain: e.target.value })
                    }
                  />
                </Field>
                <Field
                  label="证书私钥 PEM"
                  hint="私钥加密保存，不会回显；上传模式不会自动续期"
                >
                  <textarea
                    rows={6}
                    autoComplete="off"
                    required={!certificate}
                    value={form.private_key}
                    onChange={(e) =>
                      setForm({ ...form, private_key: e.target.value })
                    }
                  />
                </Field>
              </>
            )}
          </div>
          <p className="subtle">
            DNS
            凭据只保留在面板。节点自动缓存并校验证书，证书变化会重建受影响节点，可能中断连接。
          </p>
        </div>
        <div className="modal-actions">
          <button className="button primary" disabled={busy}>
            {busy ? "保存中…" : "保存证书"}
          </button>
        </div>
      </form>
    </section>
  );
}
