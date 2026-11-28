import { useEffect } from 'react';
import { ArrowUp, Check, ExternalLink, Loader2, RefreshCw, X } from 'lucide-react';
import type { AppUpdateInfo, AppUpdateProgress } from '../types';

interface Props {
  open: boolean;
  version: string;
  coreVersion: string | null;
  repoUrl: string;
  update: AppUpdateInfo | null;
  busy: boolean;
  progress: AppUpdateProgress | null;
  onClose(): void;
  onCheck(): void;
  onUpdate(): void;
  onOpenLink(url: string): void;
}

/** "About" modal: app intro, versions, update source and the update actions. */
export function AboutDialog({
  open,
  version,
  coreVersion,
  repoUrl,
  update,
  busy,
  progress,
  onClose,
  onCheck,
  onUpdate,
  onOpenLink,
}: Props) {
  useEffect(() => {
    if (!open) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onClose]);

  if (!open) return null;

  const downloading = progress !== null && progress.phase !== 'done';

  return (
    <div className="modal-overlay" onMouseDown={onClose}>
      <div
        className="modal about"
        role="dialog"
        aria-modal="true"
        aria-label="关于 Screego Launcher"
        onMouseDown={(e) => e.stopPropagation()}
      >
        <button className="icon-btn modal-close" onClick={onClose} aria-label="关闭">
          <X size={15} />
        </button>

        <div className="about-head">
          <div className="logo about-logo">S</div>
          <div>
            <h2>Screego Launcher</h2>
            <p className="about-tagline">面向局域网的 screego 桌面启动器</p>
          </div>
        </div>

        <p className="about-intro">
          Screego 的桌面启动器，面向<strong>局域网</strong>场景：HTTP 直连、无需证书，自带
          screego 内核。选好网卡即可一键启动屏幕共享服务，配置、日志、内核更新都在同一个界面里完成。
        </p>

        <div className="about-rows">
          <div className="about-row">
            <span>应用版本</span>
            <code>{version}</code>
          </div>
          <div className="about-row">
            <span>screego 内核</span>
            <code>{coreVersion ?? '未知'}</code>
          </div>
          <div className="about-row">
            <span>更新源</span>
            <code>GitHub Releases</code>
          </div>
        </div>

        {downloading && (
          <div className="progress">
            <div
              className="bar"
              style={{ width: progress.percent === null ? '60%' : `${progress.percent}%` }}
            />
          </div>
        )}

        {update && (
          <div className={`about-update${update.updateAvailable ? ' available' : ''}`}>
            {update.updateAvailable ? (
              <>
                <span className="msg">
                  发现新版本 <code>{update.latest}</code>
                </span>
                <button className="btn small primary" onClick={onUpdate} disabled={busy}>
                  {busy ? <Loader2 className="spin" size={13} /> : <ArrowUp size={13} />}
                  更新并重启
                </button>
              </>
            ) : (
              <span className="msg ok">
                <Check size={13} /> 已是最新版本（{update.current}）
              </span>
            )}
          </div>
        )}

        <div className="modal-actions">
          <button className="btn small ghost" onClick={() => onOpenLink(repoUrl)}>
            <ExternalLink size={13} />
            GitHub 仓库
          </button>
          <span className="spacer" />
          <button className="btn small" onClick={onCheck} disabled={busy}>
            {busy ? <Loader2 className="spin" size={13} /> : <RefreshCw size={13} />}
            检查更新
          </button>
          <button className="btn small primary" onClick={onClose}>
            完成
          </button>
        </div>
      </div>
    </div>
  );
}
