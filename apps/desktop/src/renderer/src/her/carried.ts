import type { Panel } from "./context";

// A panel of Her's page waiting for the page to open at an environment: carried there from another
// environment's (docs/her-team.md §17), or asked for from settings (Remote Control's rows).

let carried: Panel = null;

/** Keeps a panel for Her's page, to open as it opens next. */
export function carry(panel: Panel) {
  carried = panel;
}

/** The panel kept for Her's page, once. */
export function takeCarried(): Panel {
  const was = carried;
  carried = null;
  return was;
}

/** Opens a panel of Her's page at an environment: as the page opens there, or now if it is open there. */
export function openHerPanel(machineId: string, panel: Panel) {
  carried = panel;
  window.dispatchEvent(new CustomEvent("hermesh-her-panel", { detail: { machineId, panel } }));
}
