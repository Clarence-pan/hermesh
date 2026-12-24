import { useEffect, useState } from "react";
import type { SkillEntry, SkillsListResult } from "@hermesh/her-protocol";
import { readSkillCache, skillCacheKey, writeSkillCache, type SkillHint } from "@hermesh/core";
import { local } from "../api";
import { callResult, jsonBytes } from "./adapter";
import { useHer } from "./context";

function hintsOf(entries: SkillEntry[]): SkillHint[] {
  return entries
    .filter((s) => s.state === "active")
    .map((s) => ({
      name: s.name,
      description: s.description,
      path: s.path,
      source: s.scope === "project" ? "project" : s.scope === "system" ? "system" : s.scope === "extra" ? "extra" : "user",
    }));
}

function listParams(cwd?: string, sessionId?: string): { cwd?: string; session_id?: string } {
  if (sessionId) return { session_id: sessionId };
  if (cwd) return { cwd };
  return {};
}

async function fetchHerSkills(machineId: string, cwd?: string, sessionId?: string): Promise<SkillHint[]> {
  const response = await local.herCall({
    machineId,
    call: { request: { method: "skills/list", params: jsonBytes(listParams(cwd, sessionId)) } },
  });
  const result = callResult(response.response);
  if ("error" in result) return [];
  const listed = result.result as SkillsListResult;
  return hintsOf(listed.skills ?? []);
}

function useCachedHerSkills(machineId: string, cwd: string, sessionId: string, enabled: boolean): SkillHint[] {
  const key = skillCacheKey(machineId, `${sessionId}\0${cwd}`, "her");
  const [skills, setSkills] = useState<SkillHint[]>(() => (enabled ? readSkillCache(key) ?? [] : []));
  useEffect(() => {
    if (!enabled || !machineId) {
      setSkills([]);
      return;
    }
    const cached = readSkillCache(key);
    if (cached) {
      setSkills(cached);
      return;
    }
    let gone = false;
    void fetchHerSkills(machineId, cwd || undefined, sessionId || undefined).then(
      (next) => {
        if (gone) return;
        writeSkillCache(key, next);
        setSkills(next);
      },
      () => {
        if (!gone) setSkills([]);
      },
    );
    return () => {
      gone = true;
    };
  }, [cwd, enabled, key, machineId, sessionId]);
  return skills;
}

/** Her 对话的 skills：走 skills/list，并按环境做 30 秒本地缓存。 */
export function useHerSkills(cwd = "", sessionId = ""): SkillHint[] {
  const her = useHer();
  return useCachedHerSkills(her.machine.machineId, cwd, sessionId, true);
}

/** Session 启动页选了 Her 时，不在 Her 页上下文里，改走 LocalService.herCall。 */
export function useRemoteHerSkills(machineId: string, cwd = "", enabled = false): SkillHint[] {
  return useCachedHerSkills(machineId, cwd, "", enabled);
}
