import React from 'react';
import ReactDOM from 'react-dom/client';
import { AdminApp } from './admin/AdminApp';
import { Root } from './Root';
import { VerifyEmailView } from './VerifyEmailView';
import './styles.css';

const path = window.location.pathname.replace(/\/+$/, '');
const isAdminRoute = path === '/admin' || path.startsWith('/admin/');
const isVerifyRoute = path === '/verify';

ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    {isAdminRoute ? <AdminApp /> : isVerifyRoute ? <VerifyEmailView /> : <Root />}
  </React.StrictMode>,
);

if (import.meta.env.PROD && 'serviceWorker' in navigator) {
  window.addEventListener('load', () => {
    navigator.serviceWorker.register('/sw.js').catch(() => {
      // 离线能力不可用时，应用仍可在联网状态使用
    });
  });
}
