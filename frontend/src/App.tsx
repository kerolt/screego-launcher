import { useCallback, useEffect, useRef, useState } from 'react';
import { ArrowUp, Info, Loader2 } from 'lucide-react';
import type { AppUpdateInfo, UpdateInfo } from './types';
import { launcher, errorMessage } from './launcher';
import { useAppState } from './hooks/useAppState';
import { useAppUpdate } from './hooks/useAppUpdate';
import { useCoreManager } from './hooks/useCoreManager';
import { useToasts } from './hooks/useToasts';
import { AboutDialog } from './components/AboutDialog';
import { UpdateBanner } from './components/UpdateBanner';
import { ConfigEditor } from './components/ConfigEditor';
import { NicPicker } from './components/NicPicker';
import { ServerPanel } from './components/ServerPanel';
import { LogView } from './components/LogView';
import { CoreManagerPanel } from './components/CoreManagerPanel';
import { Toasts } from './components/Toasts';

export default function App() {
  const { state, setState } = useAppState();
  const { toasts, push } = useToasts();
  const [updateInfo, setUpdateInfo] = useState<UpdateInfo | null>(null);
  const [bannerDismissed, setBannerDismissed] = useState(false);
  const [aboutOpen, setAboutOpen] = useState(false);
  const core = useCoreManager({ push, setUpdateInfo });

  // Patch the app-update slice of AppState after a manual check without
  // waiting for the state:changed round-trip.
  const applyAppUpdate = useCallback(
    (info: AppUpdateInfo | null) => {
      setState((prev) => (prev ? { ...prev, appUpdate: info } : prev));
    },
    [setState],
  );
  const appUpdate = useAppUpdate({
    running: state?.server.running ?? false,
    push,
    applyUpdate: applyAppUpdate,
  });

  // Seed the banner from AppState (auto check at boot) and from the
  // core:update-available event; a manual check feeds setUpdateInfo too.
  useEffect(() => {
    if (state?.update?.updateAvailable) setUpdateInfo(state.update);
  }, [state?.update]);
  useEffect(
    () =>
      launcher.onUpdateAvailable((info) => {
        setUpdateInfo(info);
        setBannerDismissed(false);
      }),
    [],
  );

  // Toast on unexpected screego exit (deduped by exit timestamp).
  const seenExitAt = useRef(0);
  const lastExit = state?.server.lastExit;
  useEffect(() => {
    if (lastExit && !lastExit.intentional && lastExit.code !== 0 && lastExit.at > seenExitAt.current) {
      seenExitAt.current = lastExit.at;
      push(`screego 意外退出（code=${lastExit.code ?? 'null'}），请查看日志`);
    }
  }, [lastExit, push]);

  const selectNic = useCallback(
    async (id: string) => {
      try {
        const next = await launcher.selectNic(id);
        setState(next);
        push(
          next.server.running
            ? '网卡已切换，重启服务后生效'
            : `External IP 已切换为 ${next.selectedIp ?? id}`,
        );
      } catch (err) {
        push(errorMessage(err));
      }
    },
    [setState, push],
  );

  const refreshInterfaces = useCallback(async () => {
    try {
      setState(await launcher.refreshInterfaces());
    } catch (err) {
      push(errorMessage(err));
    }
  }, [setState, push]);

  const toggleAutoUpdate = useCallback(
    async (value: boolean) => {
      try {
        setState(await launcher.setAutoUpdate(value));
      } catch (err) {
        push(errorMessage(err));
      }
    },
    [setState, push],
  );

  if (!state) {
    return <div className="loading">加载中…</div>;
  }

  const appUpdateInfo = state.appUpdate;

  return (
    <>
      <div className="app">
        <header className="topbar">
          <div className="topbar-inner">
            <div className="brand">
              <div className="logo">S</div>
              <div>
                <h1>Screego Launcher</h1>
                <p className="tagline">局域网屏幕共享</p>
              </div>
            </div>

            <div className="topbar-actions">
              {appUpdateInfo?.updateAvailable && (
                <button
                  className="update-pill"
                  title={`新版本 ${appUpdateInfo.latest}，点击下载并重启`}
                  onClick={() => appUpdate.promptUpdate(appUpdateInfo)}
                  disabled={appUpdate.busy}
                >
                  {appUpdate.busy ? (
                    <Loader2 className="spin" size={13} />
                  ) : (
                    <ArrowUp size={13} strokeWidth={2.4} />
                  )}
                  更新
                </button>
              )}
              <button
                className="icon-btn"
                title="关于 Screego Launcher"
                aria-label="关于 Screego Launcher"
                onClick={() => setAboutOpen(true)}
              >
                <Info size={16} />
              </button>
            </div>
          </div>
        </header>

        <main className="stack">
          {updateInfo?.updateAvailable && !bannerDismissed && (
            <UpdateBanner
              info={updateInfo}
              busy={core.busy}
              onUpdate={() => void core.update()}
              onDismiss={() => setBannerDismissed(true)}
            />
          )}

          <ServerPanel state={state} push={push} />
          <NicPicker
            interfaces={state.interfaces}
            selectedId={state.selectedNicId}
            onSelect={(id) => void selectNic(id)}
            onRefresh={() => void refreshInterfaces()}
          />
          <ConfigEditor state={state} applyState={setState} push={push} />
          <CoreManagerPanel
            state={state}
            status={core.status}
            progress={core.progress}
            updateInfo={updateInfo}
            core={core}
            onToggleAutoUpdate={(v) => void toggleAutoUpdate(v)}
          />
          <LogView running={state.server.running} />
        </main>
      </div>

      <Toasts toasts={toasts} />

      <AboutDialog
        open={aboutOpen}
        version={state.appVersion}
        coreVersion={core.status?.active?.version ?? null}
        repoUrl={state.appRepoUrl}
        update={appUpdateInfo}
        busy={appUpdate.busy}
        progress={appUpdate.progress}
        onClose={() => setAboutOpen(false)}
        onCheck={() => void appUpdate.check()}
        onUpdate={() => appUpdateInfo && void appUpdate.update(appUpdateInfo)}
        onOpenLink={(url) => void launcher.openLink(url)}
      />
    </>
  );
}
