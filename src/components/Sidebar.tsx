import { useEffect, useRef, useState } from 'react';
import type { TodoList } from '../store';
import { SMART_LISTS, type Selection, type SmartListId } from '../smart';
import { syncStatusText } from '../syncStatus';
import type { SyncStatus } from '../useSync';
import { CloudIcon, ListIcon, PencilIcon, PlusIcon, TrashIcon } from './Icons';

type SidebarProps = {
  lists: TodoList[];
  selection: Selection;
  counts: Record<string, number>;
  smartCounts: Record<SmartListId, number>;
  syncStatus: SyncStatus;
  syncEmail: string | null;
  pendingCount: number;
  brandName?: string;
  isAdmin?: boolean;
  onOpenSync: () => void;
  open: boolean;
  creating: boolean;
  onCreatingChange: (creating: boolean) => void;
  onSelect: (id: string) => void;
  onSelectSmart: (id: SmartListId) => void;
  onCreate: (name: string) => void;
  onRename: (id: string, name: string) => void;
  onDelete: (list: TodoList) => void;
  onClose: () => void;
};

export function Sidebar({
  lists,
  selection,
  counts,
  smartCounts,
  syncStatus,
  syncEmail,
  pendingCount,
  brandName = 'To Do',
  isAdmin = false,
  onOpenSync,
  open,
  creating,
  onCreatingChange,
  onSelect,
  onSelectSmart,
  onCreate,
  onRename,
  onDelete,
  onClose,
}: SidebarProps) {
  const [newName, setNewName] = useState('');
  const [editingId, setEditingId] = useState<string | null>(null);
  const [draft, setDraft] = useState('');
  const skipBlurRef = useRef(false);
  const skipNewBlurRef = useRef(false);
  const newListInputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!creating) setNewName('');
    else newListInputRef.current?.focus();
  }, [creating]);

  const commitNewList = () => {
    const name = newName.trim();
    if (name) onCreate(name);
    onCreatingChange(false);
  };

  const commitRename = () => {
    if (editingId) onRename(editingId, draft);
    setEditingId(null);
  };

  return (
    <aside className={`sidebar${open ? ' is-open' : ''}`} aria-label="清单导航">
      <div className="sidebar-brand">
        <div className="brand-logo" aria-hidden="true">
          <svg viewBox="0 0 20 20" fill="none">
            <path
              d="M4.5 10.4l3.6 3.6 7.4-8"
              stroke="currentColor"
              strokeWidth="2.4"
              strokeLinecap="round"
              strokeLinejoin="round"
            />
          </svg>
        </div>
        <span className="brand-name">{brandName}</span>
        <button className="icon-button sidebar-close" type="button" onClick={onClose} aria-label="关闭清单导航">
          <svg viewBox="0 0 20 20" fill="none" aria-hidden="true">
            <path
              d="M5 5l10 10M15 5L5 15"
              stroke="currentColor"
              strokeWidth="1.7"
              strokeLinecap="round"
            />
          </svg>
        </button>
      </div>

      <div className="sidebar-section-title">智能清单</div>

      <nav className="smart-nav" aria-label="智能清单">
        {SMART_LISTS.map(({ id, name, color, Icon }) => {
          const active = selection.kind === 'smart' && selection.id === id;
          return (
            <div
              key={id}
              className={`list-item smart-item${active ? ' is-active' : ''}`}
              style={{ ['--list-color' as string]: color }}
            >
              <button
                type="button"
                className="list-select"
                aria-current={active ? 'true' : undefined}
                onClick={() => onSelectSmart(id)}
              >
                <span className="list-glyph" aria-hidden="true">
                  <Icon />
                </span>
                <span className="list-name">{name}</span>
              </button>
              <span className="list-item-end">
                <span className="list-count">{smartCounts[id]}</span>
              </span>
            </div>
          );
        })}
      </nav>

      <div className="sidebar-section-title lists-title">清单</div>

      <nav className="list-nav" aria-label="清单">
        {lists.map((list) => {
          const active = selection.kind === 'list' && selection.id === list.id;
          const editing = editingId === list.id;
          return (
            <div
              key={list.id}
              className={`list-item has-actions${active ? ' is-active' : ''}`}
              style={{ ['--list-color' as string]: list.color }}
            >
              {editing ? (
                <>
                  <span className="list-glyph" aria-hidden="true">
                    <ListIcon />
                  </span>
                  <input
                    className="list-rename-input"
                    value={draft}
                    autoFocus
                    maxLength={40}
                    aria-label="清单名称"
                    onChange={(event) => setDraft(event.target.value)}
                    onFocus={(event) => event.currentTarget.select()}
                    onBlur={() => {
                      if (skipBlurRef.current) {
                        skipBlurRef.current = false;
                        return;
                      }
                      commitRename();
                    }}
                    onKeyDown={(event) => {
                      if (event.nativeEvent.isComposing) return;
                      if (event.key === 'Enter') {
                        event.preventDefault();
                        skipBlurRef.current = false;
                        commitRename();
                      } else if (event.key === 'Escape') {
                        event.preventDefault();
                        skipBlurRef.current = true;
                        setEditingId(null);
                      }
                    }}
                  />
                </>
              ) : (
                <>
                  <button
                    type="button"
                    className="list-select"
                    aria-current={active ? 'true' : undefined}
                    onClick={() => onSelect(list.id)}
                  >
                    <span className="list-glyph" aria-hidden="true">
                      <ListIcon />
                    </span>
                    <span className="list-name" title={list.name}>
                      {list.name}
                    </span>
                  </button>

                  <span className="list-item-end">
                    <span className="list-count">{counts[list.id] ?? 0}</span>
                    <span className="list-actions">
                      <button
                        type="button"
                        className="icon-button"
                        aria-label={`重命名清单：${list.name}`}
                        title="重命名清单"
                        onClick={() => {
                          skipBlurRef.current = false;
                          setEditingId(list.id);
                          setDraft(list.name);
                        }}
                      >
                        <PencilIcon />
                      </button>
                      <button
                        type="button"
                        className="icon-button danger"
                        aria-label={`删除清单：${list.name}`}
                        title="删除清单"
                        onClick={() => onDelete(list)}
                      >
                        <TrashIcon />
                      </button>
                    </span>
                  </span>
                </>
              )}
            </div>
          );
        })}
      </nav>

      <div className="sidebar-footer">
        <button
          type="button"
          className={`sync-entry is-${syncStatus}`}
          onClick={onOpenSync}
          aria-label="打开同步与备份"
        >
          <span className={`sync-dot is-${syncStatus}`} aria-hidden="true" />
          <span className="sync-entry-text">
            <span className="sync-entry-title">{syncEmail ?? '登录以同步'}</span>
            <span className="sync-entry-meta">
              {syncStatus === 'signed-out'
                ? '本地离线可用'
                : syncStatusText(syncStatus, pendingCount)}
            </span>
          </span>
          <CloudIcon className="sync-entry-cloud" />
        </button>

        {isAdmin && (
          <a className="sidebar-admin-link" href="/admin">
            管理后台
          </a>
        )}

        {creating ? (
          <form
            className="new-list-form"
            onSubmit={(event) => {
              event.preventDefault();
              commitNewList();
            }}
          >
            <span className="new-list-glyph" aria-hidden="true">
              <ListIcon />
            </span>
            <input
              ref={newListInputRef}
              value={newName}
              maxLength={40}
              placeholder="清单名称"
              aria-label="新清单名称"
              onChange={(event) => setNewName(event.target.value)}
              onBlur={() => {
                if (skipNewBlurRef.current) {
                  skipNewBlurRef.current = false;
                  return;
                }
                commitNewList();
              }}
              onKeyDown={(event) => {
                if (event.nativeEvent.isComposing) return;
                if (event.key === 'Escape') {
                  event.preventDefault();
                  skipNewBlurRef.current = true;
                  onCreatingChange(false);
                }
              }}
            />
          </form>
        ) : (
          <button
            type="button"
            className="new-list-button"
            onClick={() => onCreatingChange(true)}
          >
            <PlusIcon />
            <span>新建清单</span>
          </button>
        )}
      </div>
    </aside>
  );
}
