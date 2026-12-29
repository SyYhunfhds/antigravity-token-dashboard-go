import { useEffect, useState } from 'react';
import { X } from 'lucide-react';
import { normalizeHexColor, TEAM_COLOR_PRESETS } from '../lib/format';

interface TeamProfileModalProps {
  open: boolean;
  initialNickname: string;
  initialColor?: string | null;
  onClose: () => void;
  onSave: (patch: { nickname: string; color: string }) => Promise<void>;
}

export function TeamProfileModal({
  open,
  initialNickname,
  initialColor,
  onClose,
  onSave,
}: TeamProfileModalProps) {
  const [nickname, setNickname] = useState(initialNickname);
  const [color, setColor] = useState(normalizeHexColor(initialColor) ?? '');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    if (open) {
      setNickname(initialNickname);
      setColor(normalizeHexColor(initialColor) ?? '');
      setError('');
    }
  }, [open, initialNickname, initialColor]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [open, onClose]);

  if (!open) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = nickname.trim();
    if (!trimmed) {
      setError('请输入昵称。');
      return;
    }
    setSaving(true);
    setError('');
    try {
      await onSave({ nickname: trimmed, color });
      onClose();
    } catch {
      setError('昵称与颜色未保存。请确认看板后台仍在运行。');
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4">
      <div className="fixed inset-0 bg-slate-950/55 backdrop-blur-[1px]" onClick={onClose} aria-hidden="true" />
      <div
        role="dialog"
        aria-modal="true"
        aria-label="编辑家庭组昵称与颜色"
        className="relative z-10 w-full max-w-sm rounded-2xl border border-slate-200 bg-white p-5 shadow-2xl dark:border-slate-700 dark:bg-slate-900"
      >
        <div className="mb-4 flex items-center justify-between">
          <h2 className="text-base font-bold text-slate-900 dark:text-white">编辑成员昵称与配色</h2>
          <button
            type="button"
            onClick={onClose}
            className="cursor-pointer rounded-lg p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700 dark:hover:bg-slate-800 dark:hover:text-slate-200"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div>
            <label htmlFor="team-nick-input" className="mb-1.5 block text-xs font-medium text-slate-600 dark:text-slate-300">
              昵称
            </label>
            <input
              id="team-nick-input"
              type="text"
              autoFocus
              value={nickname}
              onChange={(e) => setNickname(e.target.value)}
              placeholder="输入显示昵称"
              className="w-full rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 text-sm text-slate-900 focus:border-blue-500 focus:outline-none focus:ring-2 focus:ring-blue-500/20 dark:border-slate-700 dark:bg-slate-800 dark:text-white"
            />
          </div>

          <div>
            <div className="mb-2 text-xs font-medium text-slate-600 dark:text-slate-300">图表配色</div>
            <div className="grid grid-cols-8 gap-2">
              {TEAM_COLOR_PRESETS.map((preset) => (
                <button
                  key={preset}
                  type="button"
                  aria-label={`使用颜色 ${preset}`}
                  aria-pressed={color === preset}
                  onClick={() => setColor(preset)}
                  className={`h-6 w-full cursor-pointer rounded-md border-2 transition-transform hover:scale-105 ${
                    color === preset ? 'border-slate-900 dark:border-white' : 'border-transparent'
                  }`}
                  style={{ backgroundColor: preset }}
                />
              ))}
            </div>
            <div className="mt-3 flex items-center gap-2">
              <input
                type="color"
                value={color || TEAM_COLOR_PRESETS[0]}
                onChange={(e) => setColor(e.target.value.toLowerCase())}
                className="h-8 w-11 cursor-pointer rounded-md border border-slate-200 bg-transparent p-0.5 dark:border-slate-700"
              />
              <span className="font-mono-num text-xs text-slate-600 dark:text-slate-300">
                {color || '默认配色'}
              </span>
              {color && (
                <button
                  type="button"
                  onClick={() => setColor('')}
                  className="ml-auto cursor-pointer text-xs font-medium text-blue-600 hover:underline dark:text-sky-400"
                >
                  恢复默认
                </button>
              )}
            </div>
          </div>

          {error && <p className="text-xs text-rose-600 dark:text-rose-400">{error}</p>}

          <div className="flex justify-end gap-2 pt-1">
            <button
              type="button"
              onClick={onClose}
              className="cursor-pointer rounded-lg border border-slate-200 bg-white px-3.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
            >
              取消
            </button>
            <button
              type="submit"
              disabled={saving}
              className="cursor-pointer rounded-lg bg-blue-600 px-4 py-1.5 text-xs font-semibold text-white hover:bg-blue-700 disabled:opacity-50"
            >
              {saving ? '保存中…' : '保存'}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
