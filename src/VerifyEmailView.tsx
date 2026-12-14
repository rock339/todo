import { useEffect, useState } from 'react';
import { verifyEmail } from './api';
import { loadSyncSession, saveSyncSession } from './sync';

/** 邮箱验证落地页：/verify?token=... */
export function VerifyEmailView() {
  const [state, setState] = useState<'loading' | 'done' | 'error'>('loading');
  const [message, setMessage] = useState('正在验证…');

  useEffect(() => {
    const token = new URLSearchParams(window.location.search).get('token') ?? '';
    if (!token) {
      setState('error');
      setMessage('验证链接缺少 token');
      return;
    }
    let cancelled = false;
    verifyEmail(token)
      .then((result) => {
        if (cancelled) return;
        const session = loadSyncSession();
        if (session && session.email === result.user.email) {
          saveSyncSession({ ...session, emailVerified: true });
        }
        setState('done');
        setMessage(`${result.user.email} 已验证，可以正常使用同步。`);
      })
      .catch((err) => {
        if (cancelled) return;
        setState('error');
        setMessage(err instanceof Error ? err.message : '验证失败，请重新获取验证邮件');
      });
    return () => {
      cancelled = true;
    };
  }, []);

  return (
    <div className="setup-page">
      <div className="setup-card">
        <span className="setup-eyebrow">邮箱验证</span>
        <h1>{state === 'done' ? '验证成功' : state === 'error' ? '验证失败' : '正在验证'}</h1>
        <p className="setup-note">{message}</p>
        <a className="ds-button ds-button-primary" href="/">
          返回待办
        </a>
      </div>
    </div>
  );
}
