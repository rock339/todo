import { useEffect, useState } from 'react';
import App from './App';
import { SetupWizard } from './SetupWizard';
import { getSetupStatus, type SetupStatus } from './api';

/**
 * 应用入口的引导层：
 * - 首次启动（没有任何账号）先展示初始化向导；
 * - 初始化成功后重新挂载 App，让它从 localStorage 读取新会话。
 */
export function Root() {
  const [status, setStatus] = useState<SetupStatus | null | undefined>(undefined);
  const [epoch, setEpoch] = useState(0);

  useEffect(() => {
    let cancelled = false;
    getSetupStatus()
      .then((next) => {
        if (!cancelled) setStatus(next);
      })
      .catch(() => {
        // 服务端不可达时按已完成初始化处理，用户仍可离线使用本地数据。
        if (!cancelled) setStatus(null);
      });
    return () => {
      cancelled = true;
    };
  }, [epoch]);

  if (status === undefined) {
    return (
      <div className="setup-page" role="status" aria-live="polite">
        <div className="setup-card">
          <span className="setup-eyebrow">To Do</span>
          <h1>正在检查实例状态…</h1>
        </div>
      </div>
    );
  }

  if (status?.needsSetup) {
    return (
      <SetupWizard
        initialSiteName={status.siteName}
        onComplete={() => {
          setStatus({ ...status, needsSetup: false });
          setEpoch((value) => value + 1);
        }}
      />
    );
  }

  return <App key={epoch} siteName={status?.siteName ?? 'To Do'} />;
}
