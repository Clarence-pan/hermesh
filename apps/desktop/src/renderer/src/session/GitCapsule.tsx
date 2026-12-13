import { useEffect, useRef, useState, type MouseEvent as ReactMouseEvent } from "react";
import { useTranslation } from "react-i18next";
import { hasGitDeliveryBox } from "@hermesh/core";
import { GitState, PullRequestState, type Session } from "@hermesh/proto/session";
import { GitDeliveryBox } from "../GitDeliveryBox";
import { resolveGitLinks, splitMiddleEllipsis, type GitDeliveryKind, type PullRequestKind } from "../gitLinks";
import { Icon, type IconName } from "../icons";
import { copy } from "../settings/common";
import { useStore } from "../store";
import { useBranch } from "./Inspector";
import { openChanges, openProject, panelOf, setOpen as setPanelOpen, useIsChangesPanelActive } from "./files/panel";

function deliveryKind(state: GitState): GitDeliveryKind {
  switch (state) {
    case GitState.DIRTY:
      return "dirty";
    case GitState.UNPUSHED:
      return "unpushed";
    case GitState.PUSHED:
      return "pushed";
    case GitState.MERGED:
      return "merged";
    case GitState.CLEAN:
    case GitState.UNSPECIFIED:
      return "clean";
  }
}

function pullRequestKind(prNum: number, prState: PullRequestState): PullRequestKind {
  if (prNum <= 0) return "none";
  switch (prState) {
    case PullRequestState.DRAFT:
      return "draft";
    case PullRequestState.MERGED:
      return "merged";
    case PullRequestState.CLOSED:
      return "closed";
    case PullRequestState.OPEN:
    case PullRequestState.UNSPECIFIED:
      return "open";
  }
}

function BranchMiddleText({ text }: { text: string }) {
  const parts = splitMiddleEllipsis(text);
  if (!parts) return <span className="gc-br-t">{text}</span>;
  return (
    <span className="gc-br-mid">
      <span className="gc-br-head">{parts.head}</span>
      <span className="gc-br-tail">{parts.tail}</span>
    </span>
  );
}

/**
 * Concentric workspace capsule docked left-aligned directly above the composer, cornered like the composer (18px),
 * on settled coding sessions: `[ branch / #PR | +insertions −deletions ]`.
 * Left opens the unified Branch & Git Delivery popover (GitHub jump, branch copy,
 * Project Files fallback, and local folder/terminal openers); right toggles the
 * cumulative `改动` side panel.
 */
export function SessionGitCapsule({
  s,
  projectPath = "",
  machineLocal = false,
}: {
  s: Session;
  projectPath?: string;
  machineLocal?: boolean;
}) {
  const ts = useTranslation("session").t;
  const tc = useTranslation("common").t;
  const st = useStore();
  const [popoverOpen, setPopoverOpen] = useState(false);
  const wrapRef = useRef<HTMLDivElement>(null);

  const branch = useBranch(s, projectPath) ?? "";
  const changesActive = useIsChangesPanelActive(s.sessionId);

  const gs = s.gitStatus;
  const gitState = gs?.state ?? GitState.UNSPECIFIED;
  const prNum = gs?.prNumber ?? 0;
  const prState = gs?.prState ?? PullRequestState.UNSPECIFIED;

  const diff = s.progress?.diffStat;
  const filesChanged = diff?.filesChanged ?? 0;
  const ins = diff?.insertions ?? 0;
  const del = diff?.deletions ?? 0;
  const hasChanges = filesChanged > 0 || ins > 0 || del > 0;

  useEffect(() => {
    setPopoverOpen(false);
  }, [s.sessionId]);

  useEffect(() => {
    if (!popoverOpen) return;
    st.inspectSessionsGit(s.sessionId);
    const onDown = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setPopoverOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        setPopoverOpen(false);
      }
    };
    window.addEventListener("mousedown", onDown, true);
    window.addEventListener("keydown", onKey, true);
    return () => {
      window.removeEventListener("mousedown", onDown, true);
      window.removeEventListener("keydown", onKey, true);
    };
  }, [popoverOpen, s.sessionId, st]);

  if (!branch && prNum <= 0 && !hasChanges) return null;

  const links = resolveGitLinks({
    kind: deliveryKind(gitState),
    prKind: pullRequestKind(prNum, prState),
    branch: branch || gs?.branch,
    targetRef: gs?.targetRef,
    headCommit: gs?.headCommit,
    prUrl: gs?.prUrl,
    repoUrl: gs?.repoUrl,
  });
  const primaryGitUrl = links.prUrl || links.compareUrl || links.branchUrl || links.repoUrl;

  let leftIcon: IconName = "branch";
  let leftTone = "";
  if (prNum > 0) {
    if (prState === PullRequestState.MERGED || gitState === GitState.MERGED) {
      leftIcon = "gitMerged";
      leftTone = "merged";
    } else if (prState === PullRequestState.DRAFT || prState === PullRequestState.CLOSED) {
      leftIcon = "gitPushed";
      leftTone = "muted";
    } else {
      leftIcon = "gitPushed";
      leftTone = "pushed";
    }
  } else if (!branch) {
    leftIcon = "folder";
  } else if (gitState === GitState.MERGED) {
    leftTone = "merged";
  } else if (gitState === GitState.PUSHED) {
    leftTone = "pushed";
  } else if (gitState === GitState.UNPUSHED) {
    leftTone = "unpushed";
  } else if (gitState === GitState.DIRTY) {
    leftTone = "dirty";
  }

  const localAheadDot =
    prNum > 0 && (gitState === GitState.DIRTY || gitState === GitState.UNPUSHED)
      ? gitState === GitState.DIRTY
        ? "dirty"
        : "unpushed"
      : "";

  const worktreePath = s.workspaceStrategy?.worktreePath ?? "";
  const folderPath = worktreePath || projectPath;

  const openWorkspaceFolder = (to: "files" | "terminal") => {
    setPopoverOpen(false);
    if (window.hermesh?.openSessionFolder) void window.hermesh.openSessionFolder(s.sessionId, to);
    else if (folderPath) window.hermesh?.openFolder(folderPath, to);
  };

  const handleLeftClick = (e: ReactMouseEvent<HTMLButtonElement>) => {
    if ((e.metaKey || e.ctrlKey) && primaryGitUrl) {
      e.preventDefault();
      window.hermesh?.openExternal(primaryGitUrl);
      return;
    }
    setPopoverOpen((v) => !v);
  };

  const handleLeftAuxClick = (e: ReactMouseEvent<HTMLButtonElement>) => {
    if (e.button === 1 && primaryGitUrl) {
      e.preventDefault();
      window.hermesh?.openExternal(primaryGitUrl);
    }
  };

  const handleChangesClick = () => {
    setPopoverOpen(false);
    const p = panelOf(s.sessionId);
    if (changesActive) {
      setPanelOpen(p, false);
      return;
    }
    if (st.screenMachineId) st.set({ screenMachineId: null });
    openChanges(p);
  };

  const handleBrowseFiles = () => {
    setPopoverOpen(false);
    if (st.screenMachineId) st.set({ screenMachineId: null });
    openProject(panelOf(s.sessionId));
  };

  const showDeliveryCard = hasGitDeliveryBox(s);
  const finderKey =
    window.hermesh?.platform === "win32"
      ? "inspector.openInExplorer"
      : window.hermesh?.platform === "linux"
        ? "inspector.openInFinder_linux"
        : "inspector.openInFinder";

  return (
    <div className="gc-row" ref={wrapRef} data-testid="session-git-capsule">
      <div className="gc-track">
        <button
          type="button"
          className={`gc-seg gc-left ${popoverOpen ? "on" : ""}`}
          data-testid="session-git-capsule-branch"
          aria-haspopup="dialog"
          aria-expanded={popoverOpen}
          title={prNum > 0 ? (branch ? `#${prNum} · ${branch}` : `#${prNum}`) : (branch || ts("files.tree"))}
          onClick={handleLeftClick}
          onAuxClick={handleLeftAuxClick}
        >
          <Icon name={leftIcon} className={`gc-ic ${leftTone}`} />
          {prNum > 0 ? (
            <span className="gc-pr">#{prNum}</span>
          ) : branch ? (
            <BranchMiddleText text={branch} />
          ) : (
            <span className="gc-folder">{ts("files.tree")}</span>
          )}
          {localAheadDot && <span className={`gc-dot ${localAheadDot}`} aria-hidden="true" />}
        </button>
        {hasChanges && (
          <>
            <span className="gc-sep" aria-hidden="true" />
            <button
              type="button"
              className={`gc-seg gc-right ${changesActive ? "on" : ""}`}
              data-testid="session-git-capsule-changes"
              aria-pressed={changesActive}
              title={filesChanged > 0 ? ts("files.changesCount", { count: filesChanged }) : ts("files.changes")}
              onClick={handleChangesClick}
            >
              {ins > 0 || del > 0 ? (
                <>
                  {(ins > 0 || del === 0) && <span className="gc-add">+{ins.toLocaleString()}</span>}
                  {del > 0 && <span className="gc-del">−{del.toLocaleString()}</span>}
                </>
              ) : (
                <span className="gc-files">{ts("files.changesCount", { count: filesChanged })}</span>
              )}
            </button>
          </>
        )}
      </div>

      {popoverOpen && (
        <div className="gc-pop" role="dialog" aria-label={ts("inspector.branchMenu")} data-testid="session-git-popover">
          {showDeliveryCard ? (
            <div className="gc-pop-card">
              <GitDeliveryBox s={s} />
            </div>
          ) : (
            <div className="gc-pop-card">
              <div className="shover-git clean">
                <div className="shover-git-top">
                  <Icon name={branch ? "check" : "folder"} />
                  <span className="shover-state">{branch ? tc("git.hoverClean") : ts("inspector.notRepo")}</span>
                </div>
                {branch && (
                  <div className="shover-row shover-row-branch">
                    <Icon name="branch" className="sm" />
                    <code className="shover-ref" title={branch}>
                      <BranchMiddleText text={branch} />
                    </code>
                  </div>
                )}
                {branch && <div className="shover-git-hint">{tc("git.hintClean")}</div>}
              </div>
            </div>
          )}

          <div className="gc-pop-acts">
            {links.prUrl ? (
              <button
                type="button"
                className="mi"
                data-testid="session-git-open-github"
                onClick={() => {
                  setPopoverOpen(false);
                  window.hermesh?.openExternal(links.prUrl!);
                }}
              >
                <Icon name="ext" />
                <span>{prNum > 0 ? tc("git.openPrOnGitHub", { number: prNum }) : ts("content.openInBrowser")}</span>
              </button>
            ) : links.compareUrl ? (
              <button
                type="button"
                className="mi"
                data-testid="session-git-open-github"
                onClick={() => {
                  setPopoverOpen(false);
                  window.hermesh?.openExternal(links.compareUrl!);
                }}
              >
                <Icon name="ext" />
                <span>{tc("git.createPrOnGitHub")}</span>
              </button>
            ) : links.branchUrl ? (
              <button
                type="button"
                className="mi"
                data-testid="session-git-open-github"
                onClick={() => {
                  setPopoverOpen(false);
                  window.hermesh?.openExternal(links.branchUrl!);
                }}
              >
                <Icon name="ext" />
                <span>{tc("git.openBranchOnGitHub")}</span>
              </button>
            ) : null}

            {branch && (
              <button
                type="button"
                className="mi"
                data-testid="session-git-copy-branch"
                onClick={() => {
                  setPopoverOpen(false);
                  copy(st, branch);
                }}
              >
                <Icon name="copy" />
                <span>{ts("inspector.copyBranch")}</span>
              </button>
            )}

            <button
              type="button"
              className="mi"
              data-testid="session-git-open-files"
              onClick={handleBrowseFiles}
            >
              <Icon name="folder" />
              <span>{ts("files.tree")}</span>
            </button>

            {machineLocal && folderPath && (
              <>
                <div className="msep" role="separator" />
                <button
                  type="button"
                  className="mi"
                  onClick={() => openWorkspaceFolder("files")}
                >
                  <Icon name="folder" />
                  <span>{ts(finderKey)}</span>
                </button>
                <button
                  type="button"
                  className="mi"
                  onClick={() => openWorkspaceFolder("terminal")}
                >
                  <Icon name="terminal" />
                  <span>{ts("inspector.openInTerminal")}</span>
                </button>
              </>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
