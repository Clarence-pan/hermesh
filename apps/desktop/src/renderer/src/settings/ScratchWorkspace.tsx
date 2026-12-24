import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { sessions } from "../api";
import { SRow, Switch } from "./common";
import { defaultScratchPrefix, displayScratchPrefix, scratchPrefixToSave } from "./scratchPrefix";

/** 临时工作区：独立目录开关，以及开启时使用的前缀。 */
export function ScratchWorkspaceSection() {
  const { t } = useTranslation("settings");
  const [uniqueDirs, setUniqueDirs] = useState(true);
  const [prefix, setPrefix] = useState(defaultScratchPrefix);
  const [expanded, setExpanded] = useState("");
  const [configPath, setConfigPath] = useState("");
  const [err, setErr] = useState("");
  const [loaded, setLoaded] = useState(false);

  useEffect(() => {
    let live = true;
    sessions.getScratchWorkspace({}).then((s) => {
      if (!live) return;
      setUniqueDirs(s.uniqueDirs);
      setPrefix(displayScratchPrefix(s.prefix));
      setExpanded(s.expandedPath);
      setConfigPath(s.configPath);
      setLoaded(true);
    }).catch((e: unknown) => {
      if (live) setErr(e instanceof Error ? e.message : String(e));
    });
    return () => { live = false; };
  }, []);

  const save = async (nextPrefix: string, nextUnique: boolean) => {
    setErr("");
    try {
      const saved = await sessions.setScratchWorkspace({
        settings: { prefix: scratchPrefixToSave(nextPrefix), uniqueDirs: nextUnique },
      });
      setUniqueDirs(saved.uniqueDirs);
      setPrefix(displayScratchPrefix(saved.prefix));
      setExpanded(saved.expandedPath);
      setConfigPath(saved.configPath);
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : String(e));
    }
  };

  return (
    <section>
      <h2 className="fhead">{t("scratchWorkspace.title")}</h2>
      <p className="set-note">{t("scratchWorkspace.desc")}</p>
      <div className="fgroup">
        <SRow title={t("scratchWorkspace.uniqueDirs")} desc={t("scratchWorkspace.uniqueDirsDesc")}>
          <Switch
            on={uniqueDirs}
            label={t("scratchWorkspace.uniqueDirs")}
            disabled={!loaded}
            set={(on) => {
              setUniqueDirs(on);
              void save(prefix, on);
            }}
          />
        </SRow>
        <SRow title={t("scratchWorkspace.prefix")} desc={t("scratchWorkspace.prefixDesc", { path: defaultScratchPrefix })}>
          <input
            value={prefix}
            placeholder={defaultScratchPrefix}
            disabled={!loaded || !uniqueDirs}
            aria-label={t("scratchWorkspace.prefix")}
            onChange={(e) => setPrefix(e.target.value)}
            onBlur={() => void save(prefix, uniqueDirs)}
          />
        </SRow>
      </div>
      <p className="set-note">{uniqueDirs ? t("scratchWorkspace.emptyRestores") : t("scratchWorkspace.sharedNote")}</p>
      {uniqueDirs && expanded && <p className="set-note">{t("scratchWorkspace.expanded", { path: expanded })}</p>}
      {configPath && <p className="set-note">{t("scratchWorkspace.configPath", { path: configPath })}</p>}
      {err && <p className="set-note warn">{err}</p>}
    </section>
  );
}
