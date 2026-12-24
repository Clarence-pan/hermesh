import { projectRefsOf, type ProjectRef } from "@hermesh/core";
import { useStore } from "../store";

/** 当前账号下各环境的项目，供 `@` 选择器按机器区分同名项目。 */
export function useProjectRefs(): ProjectRef[] {
  const st = useStore();
  return projectRefsOf(st.projects, st.machines);
}
