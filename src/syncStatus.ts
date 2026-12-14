import type { SyncStatus } from './useSync';

export const SYNC_STATUS_LABELS: Record<SyncStatus, string> = {
  'signed-out': '未登录',
  offline: '离线',
  syncing: '同步中',
  error: '同步失败',
  pending: '待同步',
  synced: '已同步',
};

export function syncStatusText(status: SyncStatus, pendingCount: number): string {
  if (status === 'pending') return `待同步 ${pendingCount} 项`;
  return SYNC_STATUS_LABELS[status];
}
