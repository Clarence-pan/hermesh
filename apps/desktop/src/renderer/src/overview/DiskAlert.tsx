import { useTranslation } from "react-i18next";
import { Icon } from "../icons";
import { useStore } from "../store";
import { diskAlertsOf, formatDiskGb, formatDiskPct, type DiskAlert as Alert } from "./diskAlertModel";

/** 概览顶部的磁盘告警：警告为琥珀色，临界为红色并说明已阻止新建工作树。 */
export function DiskAlerts() {
  const st = useStore();
  const alerts = diskAlertsOf(st.machines);
  if (alerts.length === 0) return null;
  return (
    <>
      {alerts.map((a) => (
        <DiskAlertBanner key={a.machineId} alert={a} />
      ))}
    </>
  );
}

export function DiskAlertBanner({ alert }: { alert: Alert }) {
  const { t } = useTranslation("overview");
  const d = alert.status;
  const name = alert.local ? t("disk.thisMachine") : alert.name;
  const free = formatDiskGb(d.freeBytes);
  const pct = formatDiskPct(d.freePercent);
  const warn = d.thresholds
    ? t("disk.threshold", { size: formatDiskGb(d.thresholds.warningBytes), pct: formatDiskPct(d.thresholds.warningPercent) })
    : "";
  const crit = d.thresholds
    ? t("disk.threshold", { size: formatDiskGb(d.thresholds.criticalBytes), pct: formatDiskPct(d.thresholds.criticalPercent) })
    : "";
  const mount = d.mount || d.path;
  return (
    <div className={`ov-disk ${alert.level}`} role="alert" data-testid={`disk-alert-${alert.level}`}>
      <Icon name="warn" />
      <div>
        <b>
          {alert.level === "critical"
            ? t("disk.criticalTitle", { name, free, pct })
            : t("disk.warningTitle", { name, free, pct })}
        </b>
        <p>
          {alert.level === "critical"
            ? t("disk.criticalBody", { threshold: crit, mount })
            : t("disk.warningBody", { threshold: warn, mount })}
        </p>
      </div>
    </div>
  );
}
