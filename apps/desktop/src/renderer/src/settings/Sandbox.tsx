import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { sessions } from "../api";
import { SRow, Switch } from "./common";

type Rule = { path: string; match: string; deny: string };

type Draft = {
  enabled: boolean;
  allowUnsandboxedExec: boolean;
  rules: Rule[];
  supported: boolean;
  configPath: string;
};

const emptyRule = (): Rule => ({ path: "~/.ssh", match: "tree", deny: "deny_rw" });

/** macOS sandbox-exec settings for Her and coding agents. Default off. */
export function Sandbox() {
  const { t } = useTranslation("settings");
  const [draft, setDraft] = useState<Draft | null>(null);
  const [err, setErr] = useState("");
  const [preview, setPreview] = useState("");
  const [testPath, setTestPath] = useState("~/.ssh");
  const [testOp, setTestOp] = useState<"read" | "write">("read");
  const [testOut, setTestOut] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let live = true;
    sessions.getSandbox({}).then((s) => {
      if (!live) return;
      setDraft({
        enabled: s.enabled,
        allowUnsandboxedExec: !!s.allowUnsandboxedExec,
        rules: (s.rules ?? []).map((r) => ({ path: r.path, match: r.match || "tree", deny: r.deny || "deny_rw" })),
        supported: s.supported,
        configPath: s.configPath,
      });
    }).catch((e: unknown) => {
      if (live) setErr(e instanceof Error ? e.message : String(e));
    });
    return () => { live = false; };
  }, []);

  const save = async (next: Draft) => {
    setDraft(next);
    setErr("");
    try {
      const saved = await sessions.setSandbox({
        settings: {
          enabled: next.enabled,
          allowUnsandboxedExec: next.allowUnsandboxedExec,
          rules: next.rules.filter((r) => r.path.trim()).map((r) => ({ path: r.path.trim(), match: r.match, deny: r.deny })),
        },
      });
      setDraft({
        enabled: saved.enabled,
        allowUnsandboxedExec: !!saved.allowUnsandboxedExec,
        rules: (saved.rules ?? []).map((r) => ({ path: r.path, match: r.match || "tree", deny: r.deny || "deny_rw" })),
        supported: saved.supported,
        configPath: saved.configPath,
      });
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : String(e));
    }
  };

  if (!draft) {
    return (
      <section className="form">
        <h2 className="fhead">{t("sandbox.title")}</h2>
        <p className="set-note">{err || t("sandbox.loading")}</p>
      </section>
    );
  }

  const patchRule = (i: number, part: Partial<Rule>) => {
    const rules = draft.rules.map((r, j) => (j === i ? { ...r, ...part } : r));
    setDraft({ ...draft, rules });
  };

  return (
    <section className="form sandbox-page">
      <div className="fgroup sandbox-master">
        <SRow title={t("sandbox.master")} desc={t("sandbox.masterDesc")}>
          <Switch
            on={draft.enabled}
            label={t("sandbox.master")}
            disabled={!draft.supported}
            set={(on) => void save({ ...draft, enabled: on })}
          />
        </SRow>
      </div>
      {!draft.supported && <p className="set-note warn">{t("sandbox.macosOnly")}</p>}
      <div className="fgroup sandbox-master">
        <SRow title={t("sandbox.unsandboxed")} desc={draft.enabled ? t("sandbox.unsandboxedDesc") : t("sandbox.unsandboxedInactive")}>
          <Switch
            on={draft.allowUnsandboxedExec}
            label={t("sandbox.unsandboxed")}
            disabled={!draft.supported || !draft.enabled}
            set={(on) => void save({ ...draft, allowUnsandboxedExec: on })}
          />
        </SRow>
      </div>
      <p className="set-note">{t("sandbox.scope")}</p>
      <p className="set-note">{t("sandbox.restart")}</p>
      {err && <p className="set-note warn">{err}</p>}

      <h2 className="fhead">{t("sandbox.rules")}</h2>
      <p className="set-note">{t("sandbox.rulesDesc")}</p>
      <div className="fgroup">
        {draft.rules.length === 0 && <p className="set-note">{t("sandbox.noRules")}</p>}
        {draft.rules.map((rule, i) => (
          <div key={i} className="sandbox-rule">
            <label className="frow">
              <span className="ft">{t("sandbox.path")}</span>
              <input value={rule.path} placeholder={t("sandbox.pathHint")} onChange={(e) => patchRule(i, { path: e.target.value })} onBlur={() => void save(draft)} />
            </label>
            <label className="frow">
              <span className="ft">{t("sandbox.match")}</span>
              <select value={rule.match} onChange={(e) => { const next = { ...draft, rules: draft.rules.map((r, j) => j === i ? { ...r, match: e.target.value } : r) }; void save(next); }}>
                <option value="tree">{t("sandbox.matchTree")}</option>
                <option value="file">{t("sandbox.matchFile")}</option>
                <option value="glob">{t("sandbox.matchGlob")}</option>
              </select>
            </label>
            <label className="frow">
              <span className="ft">{t("sandbox.deny")}</span>
              <select value={rule.deny} onChange={(e) => { const next = { ...draft, rules: draft.rules.map((r, j) => j === i ? { ...r, deny: e.target.value } : r) }; void save(next); }}>
                <option value="deny_rw">{t("sandbox.denyRw")}</option>
                <option value="deny_write">{t("sandbox.denyWrite")}</option>
              </select>
            </label>
            <div className="frow">
              <span className="ft" />
              <button type="button" className="btn" onClick={() => void save({ ...draft, rules: draft.rules.filter((_, j) => j !== i) })}>{t("sandbox.remove")}</button>
            </div>
          </div>
        ))}
      </div>
      <div className="set-acts">
        <button type="button" className="btn" onClick={() => void save({ ...draft, rules: [...draft.rules, emptyRule()] })}>{t("sandbox.add")}</button>
        <button type="button" className="btn" disabled={busy} onClick={() => {
          setBusy(true);
          sessions.previewSandboxProfile({}).then((r) => setPreview(r.profile)).catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e))).finally(() => setBusy(false));
        }}>{t("sandbox.preview")}</button>
      </div>
      {preview && (
        <>
          <h2 className="fhead">{t("sandbox.previewTitle")}</h2>
          <p className="set-note">{t("sandbox.previewDesc")}</p>
          <pre className="sandbox-profile">{preview}</pre>
        </>
      )}

      <h2 className="fhead">{t("sandbox.test")}</h2>
      <p className="set-note">{t("sandbox.testDesc")}</p>
      <div className="fgroup">
        <label className="frow">
          <span className="ft">{t("sandbox.testPath")}</span>
          <input value={testPath} placeholder={t("sandbox.pathHint")} onChange={(e) => setTestPath(e.target.value)} />
        </label>
        <label className="frow">
          <span className="ft">{t("sandbox.testOp")}</span>
          <select value={testOp} onChange={(e) => setTestOp(e.target.value === "write" ? "write" : "read")}>
            <option value="read">{t("sandbox.opRead")}</option>
            <option value="write">{t("sandbox.opWrite")}</option>
          </select>
        </label>
      </div>
      <div className="set-acts">
        <button type="button" className="btn primary" disabled={busy || !draft.supported} onClick={() => {
          setBusy(true);
          setTestOut("");
          sessions.testSandboxPath({ path: testPath, op: testOp }).then((r) => {
            if (!r.supported) setTestOut(t("sandbox.macosOnly"));
            else if (r.denied) setTestOut(t("sandbox.testDenied", { path: r.expandedPath, detail: r.detail || "" }));
            else if (r.allowed) setTestOut(t("sandbox.testAllowed", { path: r.expandedPath }));
            else setTestOut(t("sandbox.testError", { detail: r.detail || String(r.exitCode) }));
          }).catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e))).finally(() => setBusy(false));
        }}>{t("sandbox.runTest")}</button>
      </div>
      {testOut && <p className="set-note">{testOut}</p>}
      {draft.configPath && <p className="set-note">{t("sandbox.configPath", { path: draft.configPath })}</p>}
    </section>
  );
}
