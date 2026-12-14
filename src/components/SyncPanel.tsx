import { useEffect, useRef, useState } from 'react';
import { parseBackup, createBackup, type BackupData } from '../backup';
import { todayKey } from '../date';
import { syncStatusText } from '../syncStatus';
import type { SyncStatus } from '../useSync';
import type { SyncSession } from '../sync';
import {
  changePassword,
  formatDateTime,
  listSessions,
  requestPasswordReset,
  resendVerification,
  revokeOtherSessions,
  revokeSession,
  type SessionInfo,
} from '../api';
import {
  CloseIcon,
  CloudIcon,
  DownloadIcon,
  LogoutIcon,
  RefreshIcon,
  UploadIcon,
} from './Icons';

type SyncPanelProps = {
  session: SyncSession | null;
  status: SyncStatus;
  pendingCount: number;
  lastSyncAt: number | null;
  syncing: boolean;
  authBusy: boolean;
  error: string | null;
  online: boolean;
  data: BackupData;
  onClose: () => void;
  onLogin: (email: string, password: string) => Promise<boolean>;
  onRegister: (email: string, password: string) => Promise<boolean>;
  onLogout: () => void;
  onSyncNow: () => void;
  onImport: (data: BackupData) => void;
  onClearError: () => void;
};

function formatSyncTime(timestamp: number | null): string {
  if (!timestamp) return '—';
  return new Date(timestamp).toLocaleString('zh-CN', { hour12: false });
}

function downloadBackup(data: BackupData): void {
  const blob = new Blob([createBackup(data)], { type: 'application/json' });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = `todo-backup-${todayKey()}.json`;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function SyncPanel({
  session,
  status,
  pendingCount,
  lastSyncAt,
  syncing,
  authBusy,
  error,
  online,
  data,
  onClose,
  onLogin,
  onRegister,
  onLogout,
  onSyncNow,
  onImport,
  onClearError,
}: SyncPanelProps) {
  const closeRef = useRef<HTMLButtonElement>(null);
  const onCloseRef = useRef(onClose);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const [mode, setMode] = useState<'login' | 'register'>('login');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [importPreview, setImportPreview] = useState<BackupData | null>(null);
  const [importError, setImportError] = useState<string | null>(null);
  const [importedSummary, setImportedSummary] = useState<string | null>(null);
  const [forgotMessage, setForgotMessage] = useState<string | null>(null);
  const [verifyMessage, setVerifyMessage] = useState<string | null>(null);

  useEffect(() => {
    onCloseRef.current = onClose;
  }, [onClose]);

  useEffect(() => {
    closeRef.current?.focus();
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onCloseRef.current();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const handleAuthSubmit = async (event: React.FormEvent) => {
    event.preventDefault();
    const ok =
      mode === 'login'
        ? await onLogin(email, password)
        : await onRegister(email, password);
    if (ok) {
      setPassword('');
      setEmail('');
    }
  };

  const handleFile = async (file: File | null) => {
    setImportError(null);
    setImportedSummary(null);
    setImportPreview(null);
    if (!file) return;
    try {
      const text = await file.text();
      setImportPreview(parseBackup(text));
    } catch (err) {
      setImportError(err instanceof Error ? err.message : '导入失败');
    }
  };

  const handleForgot = async () => {
    setForgotMessage(null);
    if (!email.trim()) {
      setForgotMessage('请先填写邮箱');
      return;
    }
    try {
      await requestPasswordReset(email.trim());
      setForgotMessage('如果该邮箱已注册，申请已提交给管理员，请等待管理员发放临时密码。');
    } catch (err) {
      setForgotMessage(err instanceof Error ? err.message : '提交失败，请稍后重试');
    }
  };

  const handleResendVerification = async () => {
    if (!session) return;
    setVerifyMessage(null);
    try {
      await resendVerification(session.token);
      setVerifyMessage('验证邮件已重新发送（未配置邮件服务时写入服务端日志）。');
    } catch (err) {
      setVerifyMessage(err instanceof Error ? err.message : '发送失败，请稍后重试');
    }
  };

  const confirmImport = () => {
    if (!importPreview) return;
    const summary = `已导入 ${importPreview.lists.length} 个清单、${importPreview.tasks.length} 个任务`;
    onImport(importPreview);
    setImportPreview(null);
    setImportedSummary(summary);
  };

  return (
    <div
      className="modal-backdrop"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <div
        className="sync-panel"
        role="dialog"
        aria-modal="true"
        aria-labelledby="sync-title"
      >
        <header className="sync-header">
          <div>
            <span className="sync-eyebrow">账户与数据</span>
            <h2 id="sync-title">同步与备份</h2>
          </div>
          <button
            type="button"
            className="icon-button"
            ref={closeRef}
            aria-label="关闭同步与备份"
            onClick={onClose}
          >
            <CloseIcon />
          </button>
        </header>

        <div className="sync-body">
          <section className="sync-section">
            <div className="sync-section-head">
              <CloudIcon />
              <h3>账号同步</h3>
            </div>

            {session ? (
              <div className="account-card">
                <div className="account-row">
                  <span className="account-email">{session.email}</span>
                  <span className={`sync-chip is-${status}`}>
                    {syncStatusText(status, pendingCount)}
                  </span>
                </div>

                <dl className="sync-metrics">
                  <div>
                    <dt>待同步</dt>
                    <dd className="ds-num">{pendingCount}</dd>
                  </div>
                  <div>
                    <dt>上次同步</dt>
                    <dd className="ds-num">{formatSyncTime(lastSyncAt)}</dd>
                  </div>
                </dl>

                {session.emailVerified === false && (
                  <div className="verify-banner" role="status">
                    <p>邮箱尚未验证。管理员开启「要求邮箱验证」后，未验证账号将无法同步。</p>
                    <button
                      type="button"
                      className="ds-button ds-button-secondary"
                      onClick={() => void handleResendVerification()}
                    >
                      重新发送验证邮件
                    </button>
                    {verifyMessage && <p className="sync-note">{verifyMessage}</p>}
                  </div>
                )}

                {error && (
                  <p className="sync-error" role="alert">
                    {error}
                  </p>
                )}

                <div className="sync-actions">
                  <button
                    type="button"
                    className="ds-button ds-button-primary"
                    onClick={onSyncNow}
                    disabled={syncing || !online}
                  >
                    <RefreshIcon />
                    {syncing ? '同步中…' : '立即同步'}
                  </button>
                  <button
                    type="button"
                    className="ds-button ds-button-secondary"
                    onClick={onLogout}
                  >
                    <LogoutIcon />
                    退出登录
                  </button>
                </div>

                <p className="sync-note">
                  {online
                    ? '本地修改会自动同步；离线写入 localStorage，恢复网络后补传。'
                    : '当前离线，修改会先保存在本地，联网后自动同步。'}
                </p>
                {session.role === 'admin' && (
                  <a className="ds-button ds-button-secondary" href="/admin">
                    管理后台
                  </a>
                )}
              </div>
            ) : (
              <form className="auth-form" onSubmit={handleAuthSubmit}>
                <div className="auth-tabs" role="tablist" aria-label="登录或注册">
                  <button
                    type="button"
                    role="tab"
                    aria-selected={mode === 'login'}
                    className={`auth-tab${mode === 'login' ? ' is-active' : ''}`}
                    onClick={() => {
                      setMode('login');
                      onClearError();
                    }}
                  >
                    登录
                  </button>
                  <button
                    type="button"
                    role="tab"
                    aria-selected={mode === 'register'}
                    className={`auth-tab${mode === 'register' ? ' is-active' : ''}`}
                    onClick={() => {
                      setMode('register');
                      onClearError();
                    }}
                  >
                    注册
                  </button>
                </div>

                <label className="ds-field">
                  <span>邮箱</span>
                  <input
                    type="email"
                    autoComplete="email"
                    required
                    value={email}
                    placeholder="you@example.com"
                    onChange={(event) => setEmail(event.target.value)}
                  />
                </label>
                <label className="ds-field">
                  <span>密码</span>
                  <input
                    type="password"
                    autoComplete={mode === 'login' ? 'current-password' : 'new-password'}
                    required
                    minLength={8}
                    value={password}
                    placeholder="至少 8 位"
                    onChange={(event) => setPassword(event.target.value)}
                  />
                </label>

                {error && (
                  <p className="sync-error" role="alert">
                    {error}
                  </p>
                )}

                <button
                  type="submit"
                  className="ds-button ds-button-primary auth-submit"
                  disabled={authBusy}
                >
                  {authBusy ? '请稍候…' : mode === 'login' ? '登录' : '创建账号'}
                </button>
                {mode === 'login' && (
                  <button
                    type="button"
                    className="auth-forgot"
                    onClick={() => void handleForgot()}
                  >
                    忘记密码？
                  </button>
                )}
                {forgotMessage && (
                  <p className="sync-note" role="status">
                    {forgotMessage}
                  </p>
                )}
                <p className="sync-note">
                  登录后本地未同步的修改会合并到该账号；离线期间仍可继续使用。
                </p>
              </form>
            )}
          </section>

          {session && (
            <>
              <SessionsSection token={session.token} />
              <SecuritySection token={session.token} />
            </>
          )}

          <section className="sync-section">
            <div className="sync-section-head">
              <DownloadIcon />
              <h3>本地备份</h3>
            </div>
            <p className="sync-note">
              导出全部清单、任务与删除记录为 JSON；导入会覆盖当前本地数据。
            </p>

            {importedSummary && (
              <p className="sync-success" role="status">
                {importedSummary}
              </p>
            )}
            {importError && (
              <p className="sync-error" role="alert">
                {importError}
              </p>
            )}

            <div className="sync-actions">
              <button
                type="button"
                className="ds-button ds-button-secondary"
                onClick={() => downloadBackup(data)}
              >
                <DownloadIcon />
                导出 JSON
              </button>
              <button
                type="button"
                className="ds-button ds-button-secondary"
                onClick={() => fileInputRef.current?.click()}
              >
                <UploadIcon />
                导入 JSON
              </button>
              <input
                ref={fileInputRef}
                type="file"
                accept=".json,application/json"
                className="visually-hidden"
                onChange={(event) => {
                  void handleFile(event.target.files?.[0] ?? null);
                  event.target.value = '';
                }}
              />
            </div>

            {importPreview && (
              <div className="import-preview" role="alert">
                <p>
                  将导入 <span className="ds-num">{importPreview.lists.length}</span>{' '}
                  个清单、<span className="ds-num">{importPreview.tasks.length}</span>{' '}
                  个任务，并覆盖当前本地数据。
                </p>
                <div className="sync-actions">
                  <button
                    type="button"
                    className="ds-button ds-button-secondary"
                    onClick={() => setImportPreview(null)}
                  >
                    取消
                  </button>
                  <button
                    type="button"
                    className="ds-button ds-button-danger"
                    onClick={confirmImport}
                  >
                    确认覆盖并导入
                  </button>
                </div>
              </div>
            )}
          </section>
        </div>
      </div>
    </div>
  );
}

function deviceLabel(userAgent: string): string {
  const ua = userAgent.toLowerCase();
  if (!ua) return '未知设备';
  if (ua.includes('iphone')) return 'iPhone';
  if (ua.includes('ipad')) return 'iPad';
  if (ua.includes('android')) return 'Android';
  if (ua.includes('mac os') || ua.includes('macintosh')) return 'Mac';
  if (ua.includes('windows')) return 'Windows';
  if (ua.includes('linux')) return 'Linux';
  return '浏览器';
}

/** 登录设备列表：展示 IP / 最近活跃时间，并支持吊销单个或全部其他会话。 */
function SessionsSection({ token }: { token: string }) {
  const [sessions, setSessions] = useState<SessionInfo[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const load = async () => {
    try {
      const result = await listSessions(token);
      setSessions(result.sessions);
    } catch (err) {
      setError(err instanceof Error ? err.message : '加载登录设备失败');
    }
  };

  useEffect(() => {
    let active = true;
    listSessions(token)
      .then((result) => {
        if (active) setSessions(result.sessions);
      })
      .catch((err) => {
        if (active) setError(err instanceof Error ? err.message : '加载登录设备失败');
      });
    return () => {
      active = false;
    };
  }, [token]);

  const revoke = async (sessionId: string) => {
    if (busy) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      await revokeSession(token, sessionId);
      setNotice('该设备已退出登录');
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : '吊销失败');
    } finally {
      setBusy(false);
    }
  };

  const revokeOthers = async () => {
    if (busy) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const result = await revokeOtherSessions(token);
      setNotice(`已退出 ${result.revoked} 个其他设备`);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : '操作失败');
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="sync-section">
      <div className="sync-section-head">
        <CloudIcon />
        <h3>登录设备</h3>
      </div>
      <p className="sync-note">
        每个会话对应一次登录。吊销后该设备的 Token 立即失效，需要重新登录。
      </p>
      {error && (
        <p className="sync-error" role="alert">
          {error}
        </p>
      )}
      {notice && (
        <p className="sync-success" role="status">
          {notice}
        </p>
      )}
      <ul className="session-list">
        {sessions.map((item) => (
          <li key={item.id} className="session-item">
            <div className="session-main">
              <span className="session-device">
                {deviceLabel(item.userAgent)}
                {item.current && <span className="session-current">当前设备</span>}
              </span>
              <span className="session-meta ds-num">
                {item.ip || '未知 IP'} · 最近活跃 {formatDateTime(item.lastSeenAt)}
              </span>
            </div>
            {!item.current && (
              <button
                type="button"
                className="ds-button ds-button-secondary"
                disabled={busy}
                onClick={() => void revoke(item.id)}
              >
                吊销
              </button>
            )}
          </li>
        ))}
        {sessions.length === 0 && <li className="admin-empty">暂无活跃会话</li>}
      </ul>
      <button
        type="button"
        className="ds-button ds-button-secondary"
        disabled={busy || sessions.filter((item) => !item.current).length === 0}
        onClick={() => void revokeOthers()}
      >
        退出其他设备
      </button>
    </section>
  );
}

/** 修改密码：成功后服务端会吊销其他会话，当前会话保留。 */
function SecuritySection({ token }: { token: string }) {
  const [current, setCurrent] = useState('');
  const [next, setNext] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    if (busy) return;
    setError(null);
    setNotice(null);
    if (next.length < 8) {
      setError('新密码至少 8 位');
      return;
    }
    setBusy(true);
    try {
      const result = await changePassword(token, current, next);
      setNotice(`密码已更新，其他 ${result.revokedSessions} 个设备已退出`);
      setCurrent('');
      setNext('');
    } catch (err) {
      setError(err instanceof Error ? err.message : '修改失败');
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="sync-section">
      <div className="sync-section-head">
        <LogoutIcon />
        <h3>修改密码</h3>
      </div>
      <form className="auth-form" onSubmit={submit}>
        <label className="ds-field">
          <span>当前密码</span>
          <input
            type="password"
            autoComplete="current-password"
            value={current}
            required
            onChange={(event) => setCurrent(event.target.value)}
          />
        </label>
        <label className="ds-field">
          <span>新密码</span>
          <input
            type="password"
            autoComplete="new-password"
            minLength={8}
            value={next}
            required
            placeholder="至少 8 位"
            onChange={(event) => setNext(event.target.value)}
          />
        </label>
        {error && (
          <p className="sync-error" role="alert">
            {error}
          </p>
        )}
        {notice && (
          <p className="sync-success" role="status">
            {notice}
          </p>
        )}
        <button type="submit" className="ds-button ds-button-primary" disabled={busy}>
          {busy ? '提交中…' : '更新密码'}
        </button>
      </form>
    </section>
  );
}
