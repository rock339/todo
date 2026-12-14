import { useEffect, useRef } from 'react';
import type { TodoList } from '../store';
import { TrashIcon } from './Icons';

type ConfirmDialogProps = {
  list: TodoList;
  taskCount: number;
  onCancel: () => void;
  onConfirm: () => void;
};

export function ConfirmDialog({ list, taskCount, onCancel, onConfirm }: ConfirmDialogProps) {
  const cancelRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    cancelRef.current?.focus();
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onCancel();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [onCancel]);

  return (
    <div
      className="modal-backdrop"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onCancel();
      }}
    >
      <div className="modal" role="dialog" aria-modal="true" aria-labelledby="delete-list-title">
        <div className="modal-icon" aria-hidden="true">
          <TrashIcon />
        </div>
        <h2 id="delete-list-title">删除清单「{list.name}」？</h2>
        <p>
          {taskCount > 0
            ? `清单中的 ${taskCount} 个任务也会一并删除，此操作无法撤销。`
            : '该清单为空，删除后无法撤销。'}
        </p>
        <div className="modal-actions">
          <button type="button" className="button secondary" ref={cancelRef} onClick={onCancel}>
            取消
          </button>
          <button type="button" className="button danger" onClick={onConfirm}>
            删除清单
          </button>
        </div>
      </div>
    </div>
  );
}
