import { useCallback, useEffect, useState } from 'react';
import { FolderX } from 'lucide-react';
import * as AppAPI from '../../bindings/storage-pilot/app/app.js';
import type { EntryRecord, PageInfo } from '../../bindings/storage-pilot/internal/store/models.js';
import type { ThemeTokens } from '../lib/constants';
import { formatDate } from '../lib/format';

interface EmptyDirsScreenProps {
  t: ThemeTokens;
  scanId: number | null;
  onPreviewCleanup: (items: Array<{ path: string; category: string }>) => void;
}

const PAGE_LIMIT = 50;

export function EmptyDirsScreen({ t, scanId, onPreviewCleanup }: EmptyDirsScreenProps) {
  const [items, setItems] = useState<EntryRecord[]>([]);
  const [page, setPage] = useState<PageInfo>({ limit: PAGE_LIMIT, offset: 0, total: 0, hasMore: false });
  const [selected, setSelected] = useState<number[]>([]);
  const [loading, setLoading] = useState(false);

  const load = useCallback(
    async (offset: number) => {
      if (!scanId) return;
      setLoading(true);
      try {
        const res = await AppAPI.GetEmptyDirectories(scanId, PAGE_LIMIT, offset);
        setItems(res.items || []);
        setPage(res.page);
        setSelected([]);
      } finally {
        setLoading(false);
      }
    },
    [scanId]
  );

  useEffect(() => {
    load(0);
  }, [load]);

  if (!scanId) {
    return (
      <div className={`rounded-xl border p-10 text-center text-xs ${t.card} ${t.muted}`}>
        No active scan selected.
      </div>
    );
  }

  const toggle = (id: number) =>
    setSelected((p) => (p.includes(id) ? p.filter((x) => x !== id) : [...p, id]));
  const toggleAll = () =>
    setSelected(selected.length === items.length && items.length > 0 ? [] : items.map((d) => d.id));

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold">Empty Directories</h1>
          <p className={`text-xs mt-0.5 ${t.muted}`}>Verified empty inspected folders. Zero auto-deletion.</p>
        </div>
        <button
          disabled={selected.length === 0}
          onClick={() =>
            onPreviewCleanup(
              items
                .filter((d) => selected.includes(d.id))
                .map((d) => ({ path: d.absPath, category: 'empty_dir' }))
            )
          }
          className={`px-3.5 py-1.5 rounded-lg text-xs font-semibold ${
            selected.length > 0
              ? 'bg-[#22D3EE] text-slate-950 cursor-pointer'
              : 'bg-white/10 text-slate-500 cursor-not-allowed'
          }`}
        >
          Preview Cleanup for Selected ({selected.length})
        </button>
      </div>

      <div className={`rounded-xl border overflow-hidden ${t.card}`}>
        <table className="w-full text-xs">
          <thead className={`text-[10px] uppercase tracking-wider border-b ${t.border} ${t.subtle}`}>
            <tr>
              <th className="w-10 px-4 py-2.5">
                <input
                  type="checkbox"
                  checked={items.length > 0 && selected.length === items.length}
                  onChange={toggleAll}
                />
              </th>
              <th className="text-left px-3 py-2.5">Folder</th>
              <th className="text-left px-3 py-2.5 hidden sm:table-cell">Path</th>
              <th className="text-right px-4 py-2.5">Modified</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-white/[0.04]">
            {items.length === 0 ? (
              <tr>
                <td colSpan={4} className={`px-4 py-8 text-center ${t.subtle}`}>
                  {loading ? 'Loading...' : 'No empty directories found in this scan.'}
                </td>
              </tr>
            ) : (
              items.map((d) => (
                <tr key={d.id} className={t.hover}>
                  <td className="px-4 py-2.5">
                    <input
                      type="checkbox"
                      checked={selected.includes(d.id)}
                      onChange={() => toggle(d.id)}
                    />
                  </td>
                  <td className="px-3 py-2.5 font-medium flex items-center gap-2">
                    <FolderX className="w-4 h-4 text-amber-400 shrink-0" />
                    <span className="truncate max-w-[200px]">{d.name}</span>
                  </td>
                  <td className={`px-3 py-2.5 hidden sm:table-cell font-mono truncate max-w-[360px] ${t.subtle}`}>
                    {d.absPath}
                  </td>
                  <td className={`px-4 py-2.5 text-right font-mono ${t.subtle}`}>
                    {formatDate(d.modifiedAt)}
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>

        {page.total > page.limit && (
          <div className={`px-4 py-2.5 border-t flex items-center justify-between text-[11px] ${t.border} ${t.muted}`}>
            <span>
              Showing {page.offset + 1}–{Math.min(page.offset + items.length, page.total)} of{' '}
              {page.total.toLocaleString()}
            </span>
            <div className="flex gap-1.5">
              <button
                disabled={page.offset === 0}
                onClick={() => load(Math.max(0, page.offset - page.limit))}
                className={`px-2.5 py-1 rounded border ${t.elevated} disabled:opacity-40 cursor-pointer`}
              >
                Prev
              </button>
              <button
                disabled={!page.hasMore}
                onClick={() => load(page.offset + page.limit)}
                className={`px-2.5 py-1 rounded border ${t.elevated} disabled:opacity-40 cursor-pointer`}
              >
                Next
              </button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
