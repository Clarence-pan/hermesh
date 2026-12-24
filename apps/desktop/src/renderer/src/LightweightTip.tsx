import { useTranslation } from "react-i18next";
import "./tray.css";

/** 冷启动进入轻量模式时，贴在托盘旁的短提示。 */
export function LightweightTip() {
  const { t } = useTranslation("main");
  return (
    <div className="lw-tip" role="status" data-testid="lightweight-cold-tip">
      {t("tray.startedLightweight")}
    </div>
  );
}
