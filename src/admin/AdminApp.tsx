import { useCallback, useEffect, useState } from 'react';
import {
  adminDeleteUser,
  adminGetSettings,
  adminGetStats,
  adminListAudit,
  adminListResetRequests,
  adminListUsers,
  adminResolveResetRequest,
  adminSetPassword,
  adminUpdateSettings,
  adminUpdateUser,
  formatDateTime,
  logout,
  type AdminStats,
  type AuditEntry,
  type AuthUser,
  type ResetRequest,
  type Role,
  type SystemSettings,
} from '../api';
import { clearSyncSession, loadSyncSession } from '../sync';

type Tab = 'overview' | 'users' | 'resets' | 'settings' | 'audit';

const TABS: { id: Tab; label: string }[] = [
  { id: 'overview', label: '概览' },
  { id: 'users', label: '用户' },
  { id: 'resets', label: '重置申请' },
  { id: 'settings', label: '系统设置' },
  { id: 'audit', label: '审计日志' },
];

const PAGE_SIZE = 10;

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : '操作失败，请稍后重试';
}

function AdminGate({ message }: { message: string }) {
  return (
    <div className="setup-page">
      <div className="setup-card">
        <span className="setup-eyebrow">管理后台</span>
        <h1>{message}</h1>
        <a className="ds-button ds-button-primary" href="/">
          返回待办
        </a>
      </div>
    </div>
  );
}

/** 管理后台独立入口（/admin），只允许 admin 角色访问。 */
export function AdminApp() {
  const session = loadSyncSession();
  const [tab, setTab] = useState<Tab>('overview');

  if (!session) {
    return <AdminGate message="请先登录管理员账号" />;
  }
  if (session.role !== 'admin') {
    return <AdminGate message="当前账号没有管理员权限，或会话版本过旧，请重新登录" />;
  }

  const handleLogout = () => {
    void logout(session.token).catch(() => {
      // 服务端不可达也允许本地退出
    });
    clearSyncSession();
    window.location.assign('/');
  };

  return (
    <div className="admin-page">
      <header className="admin-topbar">
        <div className="admin-brand">
          <span className="brand-logo" aria-hidden="true">
            <svg viewBox="0 0 20 20" fill="none">
              <path
                d="M4.5 10.4l3.6 3.6 7.4-8"
                stroke="currentColor"
                strokeWidth="2.4"
                strokeLinecap="round"
                strokeLinejoin="round"
              />
            </svg>
          </span>
          <div>
            <div className="admin-title">管理后台</div>
            <div className="admin-subtitle">{session.email}</div>
          </div>
        </div>
        <nav className="admin-tabs" aria-label="管理后台导航">
          {TABS.map((item) => (
            <button
              key={item.id}
              type="button"
              role="tab"
              aria-selected={tab === item.id}
              className={`admin-tab${tab === item.id ? ' is-active' : ''}`}
              onClick={() => setTab(item.id)}
            >
              {item.label}
            </button>
          ))}
        </nav>
        <div className="admin-actions">
          <a className="ds-button ds-button-secondary" href="/">
            返回待办
          </a>
          <button type="button" className="ds-button ds-button-secondary" onClick={handleLogout}>
            退出登录
          </button>
        </div>
      </header>

      <main className="admin-main">
        {tab === 'overview' && <OverviewPanel token={session.token} />}
        {tab === 'users' && <UsersPanel token={session.token} currentEmail={session.email} />}
        {tab === 'resets' && <ResetPanel token={session.token} />}
        {tab === 'settings' && <SettingsPanel token={session.token} />}
        {tab === 'audit' && <AuditPanel token={session.token} />}
      </main>
    </div>
  );
}

function Panel({ title, description, children }: {
  title: string;
  description?: string;
  children: React.ReactNode;
}) {
  return (
    <section className="admin-panel">
      <header>
        <h2>{title}</h2>
        {description && <p>{description}</p>}
      </header>
      {children}
    </section>
  );
}

function OverviewPanel({ token }: { token: string }) {
  const [stats, setStats] = useState<AdminStats | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    adminGetStats(token)
      .then((result) => setStats(result.stats))
      .catch((err) => setError(errorMessage(err)));
  }, [token]);

  const cards = [
    { key: 'users', label: '用户总数' },
    { key: 'admins', label: '管理员' },
    { key: 'disabledUsers', label: '已停用' },
    { key: 'activeSessions', label: '活跃会话' },
    { key: 'lists', label: '清单' },
    { key: 'tasks', label: '任务' },
    { key: 'pendingResets', label: '待处理重置' },
  ];

  return (
    <Panel title="概览" description="实例的关键计数，数据来自服务端实时统计。">
      {error && <p className="sync-error" role="alert">{error}</p>}
      <div className="admin-stat-grid">
        {cards.map((card) => (
          <div className="admin-stat-card" key={card.key}>
            <span className="admin-stat-label">{card.label}</span>
            <span className="admin-stat-value ds-num">{stats ? stats[card.key] ?? 0 : '—'}</span>
          </div>
        ))}
      </div>
    </Panel>
  );
}

function UsersPanel({ token, currentEmail }: { token: string; currentEmail: string }) {
  const [users, setUsers] = useState<AuthUser[]>([]);
  const [total, setTotal] = useState(0);
  const [offset, setOffset] = useState(0);
  const [query, setQuery] = useState('');
  const [searchInput, setSearchInput] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [resetTarget, setResetTarget] = useState<string | null>(null);
  const [resetPassword, setResetPassword] = useState('');
  const [confirmDelete, setConfirmDelete] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    setError(null);
    try {
      const result = await adminListUsers(token, { limit: PAGE_SIZE, offset, query });
      setUsers(result.users);
      setTotal(result.total);
    } catch (err) {
      setError(errorMessage(err));
    }
  }, [token, offset, query]);

  useEffect(() => {
    void load();
  }, [load]);

  const run = async (action: () => Promise<unknown>, message: string) => {
    if (busy) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      await action();
      setNotice(message);
      await load();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Panel title="用户管理" description="停用会立即吊销该用户所有会话；删除会级联清理其清单、任务与同步数据。">
      <div className="admin-toolbar">
        <input
          type="search"
          aria-label="搜索用户"
          placeholder="按邮箱或名称搜索"
          value={searchInput}
          onChange={(event) => setSearchInput(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Enter') {
              setOffset(0);
              setQuery(searchInput.trim());
            }
          }}
        />
        <button
          type="button"
          className="ds-button ds-button-secondary"
          onClick={() => {
            setOffset(0);
            setQuery(searchInput.trim());
          }}
        >
          搜索
        </button>
        <span className="admin-toolbar-count ds-num">共 {total} 人</span>
      </div>

      {error && <p className="sync-error" role="alert">{error}</p>}
      {notice && <p className="sync-success" role="status">{notice}</p>}

      <div className="admin-table-wrap">
        <table className="admin-table">
          <thead>
            <tr>
              <th scope="col">邮箱</th>
              <th scope="col">角色</th>
              <th scope="col">状态</th>
              <th scope="col">验证</th>
              <th scope="col">创建时间</th>
              <th scope="col">操作</th>
            </tr>
          </thead>
          <tbody>
            {users.map((user) => {
              const isSelf = user.email === currentEmail;
              return (
                <tr key={user.id}>
                  <td>
                    <span className="admin-user-email">{user.email}</span>
                    {user.displayName && (
                      <span className="admin-user-name">{user.displayName}</span>
                    )}
                  </td>
                  <td>
                    <span className={`admin-badge ${user.role === 'admin' ? 'is-admin' : ''}`}>
                      {user.role === 'admin' ? '管理员' : '用户'}
                    </span>
                  </td>
                  <td>
                    <span className={`admin-badge ${user.disabled ? 'is-danger' : 'is-ok'}`}>
                      {user.disabled ? '已停用' : '正常'}
                    </span>
                  </td>
                  <td>
                    <span className={`admin-badge ${user.emailVerified ? 'is-ok' : ''}`}>
                      {user.emailVerified ? '已验证' : '未验证'}
                    </span>
                  </td>
                  <td className="ds-num">{formatDateTime(user.createdAt)}</td>
                  <td>
                    <div className="admin-row-actions">
                      <button
                        type="button"
                        className="ds-button ds-button-secondary"
                        disabled={isSelf || busy}
                        onClick={() => run(
                          () => adminUpdateUser(token, user.id, { disabled: !user.disabled }),
                          user.disabled ? '已启用该账号' : '已停用该账号',
                        )}
                      >
                        {user.disabled ? '启用' : '停用'}
                      </button>
                      <button
                        type="button"
                        className="ds-button ds-button-secondary"
                        disabled={isSelf || busy}
                        onClick={() => run(
                          () => adminUpdateUser(token, user.id, {
                            role: (user.role === 'admin' ? 'user' : 'admin') as Role,
                          }),
                          '角色已更新',
                        )}
                      >
                        {user.role === 'admin' ? '取消管理员' : '设为管理员'}
                      </button>
                      <button
                        type="button"
                        className="ds-button ds-button-secondary"
                        disabled={isSelf || busy}
                        onClick={() => {
                          setResetTarget(user.id);
                          setResetPassword('');
                          setConfirmDelete(null);
                        }}
                      >
                        重置密码
                      </button>
                      <button
                        type="button"
                        className="ds-button ds-button-danger"
                        disabled={isSelf || busy}
                        onClick={() => {
                          if (confirmDelete === user.id) {
                            void run(() => adminDeleteUser(token, user.id), '用户已删除');
                            setConfirmDelete(null);
                          } else {
                            setConfirmDelete(user.id);
                            setResetTarget(null);
                          }
                        }}
                      >
                        {confirmDelete === user.id ? '确认删除' : '删除'}
                      </button>
                    </div>
                    {resetTarget === user.id && (
                      <div className="admin-inline-form">
                        <input
                          type="password"
                          aria-label={`为 ${user.email} 设置临时密码`}
                          placeholder="临时密码（至少 8 位）"
                          value={resetPassword}
                          onChange={(event) => setResetPassword(event.target.value)}
                        />
                        <button
                          type="button"
                          className="ds-button ds-button-primary"
                          disabled={busy || resetPassword.length < 8}
                          onClick={() => {
                            void run(
                              () => adminSetPassword(token, user.id, resetPassword),
                              '临时密码已设置，该用户所有会话已吊销',
                            );
                            setResetTarget(null);
                          }}
                        >
                          保存
                        </button>
                      </div>
                    )}
                  </td>
                </tr>
              );
            })}
            {users.length === 0 && (
              <tr>
                <td colSpan={6} className="admin-empty">没有匹配的用户</td>
              </tr>
            )}
          </tbody>
        </table>
      </div>

      <Pagination
        offset={offset}
        total={total}
        pageSize={PAGE_SIZE}
        onChange={(next) => setOffset(next)}
      />
    </Panel>
  );
}

function ResetPanel({ token }: { token: string }) {
  const [requests, setRequests] = useState<ResetRequest[]>([]);
  const [total, setTotal] = useState(0);
  const [passwords, setPasswords] = useState<Record<string, string>>({});
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const result = await adminListResetRequests(token, { status: 'pending', limit: 50 });
      setRequests(result.requests);
      setTotal(result.total);
    } catch (err) {
      setError(errorMessage(err));
    }
  }, [token]);

  useEffect(() => {
    void load();
  }, [load]);

  const resolve = async (request: ResetRequest) => {
    const password = passwords[request.id] ?? '';
    if (password.length < 8) return;
    setError(null);
    setNotice(null);
    try {
      await adminResolveResetRequest(token, request.id, password);
      setNotice(`已为 ${request.email} 设置临时密码，请通过安全渠道告知用户`);
      await load();
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  return (
    <Panel title="密码重置申请" description="用户提交「忘记密码」后会出现在这里。系统不发邮件，由管理员设置临时密码并线下告知。">
      {error && <p className="sync-error" role="alert">{error}</p>}
      {notice && <p className="sync-success" role="status">{notice}</p>}
      {requests.length === 0 ? (
        <p className="admin-empty">暂无待处理申请（共 {total} 条）</p>
      ) : (
        <ul className="admin-reset-list">
          {requests.map((request) => (
            <li key={request.id} className="admin-reset-item">
              <div>
                <span className="admin-user-email">{request.email}</span>
                <span className="admin-user-name">申请时间 {formatDateTime(request.createdAt)}</span>
              </div>
              <div className="admin-inline-form">
                <input
                  type="password"
                  aria-label={`为 ${request.email} 设置临时密码`}
                  placeholder="临时密码（至少 8 位）"
                  value={passwords[request.id] ?? ''}
                  onChange={(event) => setPasswords((prev) => ({
                    ...prev,
                    [request.id]: event.target.value,
                  }))}
                />
                <button
                  type="button"
                  className="ds-button ds-button-primary"
                  disabled={(passwords[request.id] ?? '').length < 8}
                  onClick={() => void resolve(request)}
                >
                  生成并关闭申请
                </button>
              </div>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  );
}

function SettingsPanel({ token }: { token: string }) {
  const [settings, setSettings] = useState<SystemSettings | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    adminGetSettings(token)
      .then((result) => setSettings(result.settings))
      .catch((err) => setError(errorMessage(err)));
  }, [token]);

  const save = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!settings || busy) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const result = await adminUpdateSettings(token, settings);
      setSettings(result.settings);
      setNotice('设置已保存');
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Panel title="系统设置" description="修改会立即生效；会话有效期只影响之后创建的新会话。">
      {error && <p className="sync-error" role="alert">{error}</p>}
      {notice && <p className="sync-success" role="status">{notice}</p>}
      {settings && (
        <form className="admin-settings-form" onSubmit={save}>
          <label className="ds-field">
            <span>站点名称</span>
            <input
              type="text"
              value={settings.siteName}
              maxLength={80}
              onChange={(event) => setSettings({ ...settings, siteName: event.target.value })}
            />
          </label>
          <label className="ds-field">
            <span>会话有效期（天）</span>
            <input
              type="number"
              min={1}
              max={365}
              value={settings.sessionDays}
              onChange={(event) => setSettings({
                ...settings,
                sessionDays: Number(event.target.value),
              })}
            />
          </label>
          <label className="ds-field">
            <span>登录失败上限（次）</span>
            <input
              type="number"
              min={1}
              max={20}
              value={settings.maxLoginAttempts}
              onChange={(event) => setSettings({
                ...settings,
                maxLoginAttempts: Number(event.target.value),
              })}
            />
          </label>
          <label className="ds-field">
            <span>锁定时长（分钟）</span>
            <input
              type="number"
              min={1}
              max={1440}
              value={settings.lockoutMinutes}
              onChange={(event) => setSettings({
                ...settings,
                lockoutMinutes: Number(event.target.value),
              })}
            />
          </label>
          <label className="admin-checkbox">
            <input
              type="checkbox"
              checked={settings.allowRegistration}
              onChange={(event) => setSettings({
                ...settings,
                allowRegistration: event.target.checked,
              })}
            />
            <span>允许新用户自助注册</span>
          </label>
          <label className="admin-checkbox">
            <input
              type="checkbox"
              checked={settings.requireEmailVerification}
              onChange={(event) => setSettings({
                ...settings,
                requireEmailVerification: event.target.checked,
              })}
            />
            <span>要求邮箱验证后才能同步</span>
          </label>
          <button type="submit" className="ds-button ds-button-primary" disabled={busy}>
            {busy ? '保存中…' : '保存设置'}
          </button>
        </form>
      )}
    </Panel>
  );
}

function AuditPanel({ token }: { token: string }) {
  const [entries, setEntries] = useState<AuditEntry[]>([]);
  const [total, setTotal] = useState(0);
  const [offset, setOffset] = useState(0);
  const [action, setAction] = useState('');
  const [actionInput, setActionInput] = useState('');
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const result = await adminListAudit(token, { limit: PAGE_SIZE, offset, action });
      setEntries(result.entries);
      setTotal(result.total);
    } catch (err) {
      setError(errorMessage(err));
    }
  }, [token, offset, action]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <Panel title="审计日志" description="记录登录、密码与会话变更、用户管理与设置修改等安全事件。">
      <div className="admin-toolbar">
        <input
          type="search"
          aria-label="按动作筛选审计"
          placeholder="动作，例如 auth.login"
          value={actionInput}
          onChange={(event) => setActionInput(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Enter') {
              setOffset(0);
              setAction(actionInput.trim());
            }
          }}
        />
        <button
          type="button"
          className="ds-button ds-button-secondary"
          onClick={() => {
            setOffset(0);
            setAction(actionInput.trim());
          }}
        >
          筛选
        </button>
        <span className="admin-toolbar-count ds-num">共 {total} 条</span>
      </div>

      {error && <p className="sync-error" role="alert">{error}</p>}

      <div className="admin-table-wrap">
        <table className="admin-table">
          <thead>
            <tr>
              <th scope="col">时间</th>
              <th scope="col">动作</th>
              <th scope="col">操作者</th>
              <th scope="col">对象</th>
              <th scope="col">详情</th>
              <th scope="col">IP</th>
            </tr>
          </thead>
          <tbody>
            {entries.map((entry) => (
              <tr key={entry.id}>
                <td className="ds-num">{formatDateTime(entry.createdAt)}</td>
                <td><code className="admin-code">{entry.action}</code></td>
                <td>{entry.actorEmail || '—'}</td>
                <td>{entry.targetEmail || entry.targetId || '—'}</td>
                <td>{entry.detail || '—'}</td>
                <td className="ds-num">{entry.ip || '—'}</td>
              </tr>
            ))}
            {entries.length === 0 && (
              <tr>
                <td colSpan={6} className="admin-empty">没有匹配的审计记录</td>
              </tr>
            )}
          </tbody>
        </table>
      </div>

      <Pagination
        offset={offset}
        total={total}
        pageSize={PAGE_SIZE}
        onChange={(next) => setOffset(next)}
      />
    </Panel>
  );
}

function Pagination({ offset, total, pageSize, onChange }: {
  offset: number;
  total: number;
  pageSize: number;
  onChange: (offset: number) => void;
}) {
  const page = Math.floor(offset / pageSize) + 1;
  const pages = Math.max(1, Math.ceil(total / pageSize));
  return (
    <div className="admin-pagination">
      <button
        type="button"
        className="ds-button ds-button-secondary"
        disabled={offset === 0}
        onClick={() => onChange(Math.max(0, offset - pageSize))}
      >
        上一页
      </button>
      <span className="ds-num">
        {page} / {pages}
      </span>
      <button
        type="button"
        className="ds-button ds-button-secondary"
        disabled={offset + pageSize >= total}
        onClick={() => onChange(offset + pageSize)}
      >
        下一页
      </button>
    </div>
  );
}
