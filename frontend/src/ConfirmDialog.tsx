import { useEffect, useRef, useState } from 'react';
import type { DialogRequest } from './types';

export function ConfirmDialog({
  request,
  onClose,
}: {
  request: DialogRequest | null;
  onClose: () => void;
}) {
  const [value, setValue] = useState('');
  const inputRef = useRef<HTMLInputElement>(null);
  const confirmRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!request) return;
    setValue(request.initialValue ?? '');
    const timer = window.setTimeout(() => {
      if (request.inputLabel || request.requireMatchText) {
        inputRef.current?.focus();
      } else {
        confirmRef.current?.focus();
      }
    }, 0);
    return () => window.clearTimeout(timer);
  }, [request]);

  useEffect(() => {
    if (!request) return;
    function onKey(e: KeyboardEvent) {
      if (e.key === 'Escape') {
        e.preventDefault();
        onClose();
      }
    }
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [request, onClose]);

  if (!request) return null;

  const needsInput = !!request.inputLabel;
  const needsMatch = !!request.requireMatchText;
  const inputValid = !needsInput || value.trim().length > 0;
  const matchValid = !needsMatch || value === request.requireMatchText;
  const canConfirm = inputValid && matchValid;

  return (
    <div
      className="overlay"
      role="presentation"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <form
        className="dialog-card"
        role="dialog"
        aria-modal="true"
        aria-labelledby="dialog-title"
        onSubmit={(e) => {
          e.preventDefault();
          if (!canConfirm) return;
          const cb = request.onConfirm;
          const submitted = value.trim();
          onClose();
          cb(needsMatch ? value : submitted);
        }}
      >
        <h2 id="dialog-title">{request.title}</h2>
        <p className="dialog-message">{request.message}</p>
        {(needsInput || needsMatch) && (
          <label>
            {needsMatch ? `Type "${request.requireMatchText}" to confirm` : request.inputLabel}
            <input
              ref={inputRef}
              value={value}
              placeholder={request.inputPlaceholder ?? request.requireMatchText ?? ''}
              onChange={(e) => setValue(e.target.value)}
            />
          </label>
        )}
        <div className="actions dialog-actions">
          <button type="button" onClick={onClose}>
            Cancel
          </button>
          <button
            ref={confirmRef}
            type="submit"
            disabled={!canConfirm}
            className={request.danger ? 'danger' : 'primary'}
          >
            {request.confirmLabel ?? 'Confirm'}
          </button>
        </div>
      </form>
    </div>
  );
}
