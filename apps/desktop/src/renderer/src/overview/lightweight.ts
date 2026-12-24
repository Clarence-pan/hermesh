/** 概览页头部分段栏右侧：立刻进入轻量模式，和设置/托盘开关同一条偏好。 */
export function enterLightweightFromOverview(
  setPreferences: ((p: { lightweightMode: true }) => Promise<unknown> | unknown) | undefined,
) {
  return setPreferences?.({ lightweightMode: true });
}
