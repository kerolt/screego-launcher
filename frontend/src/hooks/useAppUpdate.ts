import { useCallback, useEffect, useState } from 'react';
import type { AppUpdateInfo, AppUpdateProgress } from '../types';
import { launcher, errorMessage } from '../launcher';

export interface AppUpdateHook {
  /** A check or download is in flight */
  busy: boolean;
  progress: AppUpdateProgress | null;
  check(): Promise<AppUpdateInfo | null>;
  update(info: AppUpdateInfo): Promise<void>;
  /** Confirms (and warns about the service restart) before updating. */
  promptUpdate(info: AppUpdateInfo): void;
}

/**
 * Launcher self-update: checks the app's own GitHub releases and, once the Go
 * side has staged the new bundle, restarts into it. Failed updates fall back
 * to the release page because they usually mean "this build can't replace
 * itself" (dev binary, read-only location, unsupported platform).
 */
export function useAppUpdate(opts: {
  running: boolean;
  push(message: string): void;
  applyUpdate(info: AppUpdateInfo | null): void;
}): AppUpdateHook {
  const { running, push, applyUpdate } = opts;
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState<AppUpdateProgress | null>(null);

  useEffect(
    () =>
      launcher.onAppUpdateProgress((p) => {
        if (p.phase === 'error' || p.phase === 'done') {
          setProgress(null);
          if (p.message) push(p.message);
          return;
        }
        setProgress(p);
      }),
    [push],
  );

  const check = useCallback(async () => {
    setBusy(true);
    try {
      const info = await launcher.checkAppUpdate();
      applyUpdate(info);
      push(info.updateAvailable ? `发现新版本 ${info.latest}` : `应用已是最新版本（${info.current}）`);
      return info;
    } catch (err) {
      push(`检查应用更新失败：${errorMessage(err)}`);
      return null;
    } finally {
      setBusy(false);
    }
  }, [applyUpdate, push]);

  const update = useCallback(
    async (info: AppUpdateInfo) => {
      setBusy(true);
      setProgress({ phase: 'download', percent: 0 });
      push(`正在下载 ${info.latest}…`);
      try {
        const restarting = await launcher.updateApp();
        if (!restarting) {
          setBusy(false);
          setProgress(null);
          push(`应用已是最新版本（${info.current}）`);
          return;
        }
        // The Go side quits right after this resolves; keep the spinner up.
        push('更新已就绪，正在重启应用…');
      } catch (err) {
        setBusy(false);
        setProgress(null);
        push(`更新失败，已打开下载页面：${errorMessage(err)}`);
        void launcher.openLink(info.releaseUrl);
      }
    },
    [push],
  );

  const promptUpdate = useCallback(
    (info: AppUpdateInfo) => {
      const tail = running
        ? '更新期间会停止正在运行的 screego 服务，并随应用一起重启。'
        : '更新后应用会自动重启。';
      const message =
        `发现新版本 ${info.latest}（当前 ${info.current}）。\n\n` +
        `将下载新版本并替换当前应用。${tail}\n\n是否继续？`;
      if (!window.confirm(message)) return;
      void update(info);
    },
    [running, update],
  );

  return { busy, progress, check, update, promptUpdate };
}
