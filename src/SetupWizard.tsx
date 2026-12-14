import { useState } from 'react';
import { initSetup } from './api';
import { saveSyncSession } from './sync';

type SetupWizardProps = {
  initialSiteName: string;
  onComplete: () => void;
};

/** 首次启动引导：只在实例还没有任何账号时出现，创建第一个管理员。 */
export function SetupWizard({ initialSiteName, onComplete }: SetupWizardProps) {
  const [siteName, setSiteName] = useState(initialSiteName || 'To Do');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [confirm, setConfirm] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    if (busy) return;
    setError(null);
    if (password.length < 8) {
      setError('密码至少 8 位');
      return;
    }
    if (password !== confirm) {
      setError('两次输入的密码不一致');
      return;
    }
    setBusy(true);
    try {
      const result = await initSetup({
        email: email.trim(),
        password,
        siteName: siteName.trim(),
      });
      saveSyncSession({
        token: result.token,
        email: result.email,
        role: result.role,
        cursor: 0,
        lastSyncAt: null,
      });
      onComplete();
    } catch (err) {
      setError(err instanceof Error ? err.message : '初始化失败，请稍后重试');
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="setup-page">
      <form className="setup-card" onSubmit={submit} aria-labelledby="setup-title">
        <span className="setup-eyebrow">首次启动</span>
        <h1 id="setup-title">初始化管理员</h1>
        <p className="setup-note">
          创建第一个管理员账号。完成后即可登录待办，并在「管理后台」管理用户、系统设置与审计日志。
        </p>

        <label className="ds-field">
          <span>站点名称</span>
          <input
            type="text"
            value={siteName}
            maxLength={80}
            placeholder="团队待办"
            onChange={(event) => setSiteName(event.target.value)}
          />
        </label>

        <label className="ds-field">
          <span>管理员邮箱</span>
          <input
            type="email"
            autoComplete="email"
            required
            value={email}
            placeholder="admin@example.com"
            onChange={(event) => setEmail(event.target.value)}
          />
        </label>

        <label className="ds-field">
          <span>密码</span>
          <input
            type="password"
            autoComplete="new-password"
            required
            minLength={8}
            value={password}
            placeholder="至少 8 位"
            onChange={(event) => setPassword(event.target.value)}
          />
        </label>

        <label className="ds-field">
          <span>确认密码</span>
          <input
            type="password"
            autoComplete="new-password"
            required
            minLength={8}
            value={confirm}
            placeholder="再输入一次"
            onChange={(event) => setConfirm(event.target.value)}
          />
        </label>

        {error && (
          <p className="sync-error" role="alert">
            {error}
          </p>
        )}

        <button type="submit" className="ds-button ds-button-primary setup-submit" disabled={busy}>
          {busy ? '正在初始化…' : '创建管理员并进入'}
        </button>
        <p className="setup-hint">
          也可以跳过页面，通过环境变量 TODO_ADMIN_EMAIL / TODO_ADMIN_PASSWORD 在启动时创建。
        </p>
      </form>
    </div>
  );
}
