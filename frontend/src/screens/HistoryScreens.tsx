import { useCallback, useEffect, useState } from 'react';
import * as AppAPI from '../../bindings/storage-pilot/app/app.js';
import type {
  CleanupOperationRecord,
  PageInfo,
  ScanRecord,
} from '../../bindings/storage-pilot/internal/store/models.js';
import type { ThemeTokens } from '../lib/constants';
import { formatBytes, formatDateTime, formatDurationMs, type ByteUnit } from '../lib/format';

interface ScanHistoryScreenProps {
  t: ThemeTokens;
  isDark: boolean;
  unit: ByteUnit;
  scans: ScanRecord[];
  activeScanId: number | null;
  onSelectScan: (id: number) => void;
}

export function ScanHistoryScreen({
  t,
  isDark,
  unit,
  scans,
  activeScanId,
  onSelectScan,
}: ScanHistoryScreenProps) {
  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-lg font-semibold">Scan History</h1>
        <p className={`text-xs mt-0.5 ${t.muted}`}>
          Click any persisted scan to switch your active workspace context.
        </p>
      </div>
      <div className={`rounded-xl border overflow-hidden ${t.card}`}>
        <table className="w-full text-xs">
          <thead className={`text-[10px] uppercase tracking-wider border-b ${t.border} ${t.subtle}`}>
            <tr>
              <th className="text-left px-4 py-2.5">Root Path</th>
              <th className="text-left px-3 py-2.5">Status</th>
              <th className="text-right px-3 py-2.5 hidden sm:table-cell">Files</th>
              <th className="text-right px-3 py-2.5">Total Bytes</th>
              <th className="text-right px-4 py-2.5 hidden md:table-cell">Duration</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-white/[0.04]">
            {scans.length === 0 ? (
              <tr>
                <td colSpan={5} className={`px-4 py-8 text-center ${t.subtle}`}>
                  No scans recorded yet.
                </td>
              </tr>
            ) : (
              scans.map((sc) => (
                <tr
                  key={sc.id}
                  onClick={() => onSelectScan(sc.id)}
                  className={`${t.hover} cursor-pointer ${
                    sc.id === activeScanId ? (isDark ? 'bg-[#22D3EE]/8' : 'bg-cyan-50') : ''
                  }`}
                >
                  <td className="px-4 py-2.5 font-mono font-medium">
                    <div className="truncate max-w-[300px]">{sc.rootPath}</div>
                    <div className={`text-[10px] ${t.subtle}`}>{formatDateTime(sc.startedAt)}</div>
                  </td>
                  <td className="px-3 py-2.5">
                    <span
                      className={`text-[10px] px-2 py-0.5 rounded-full font-medium capitalize ${
                        sc.status === 'completed'
                          ? 'bg-emerald-500/15 text-emerald-400'
                          : sc.status === 'cancelled'
                          ? 'bg-amber-500/15 text-amber-400'
                          : 'bg-rose-500/15 text-rose-400'
                      }`}
                    >
                      {sc.status}
                    </span>
                  </td>
                  <td className="px-3 py-2.5 text-right hidden sm:table-cell font-mono tabular-nums">
                    {sc.totalFiles.toLocaleString()}
                  </td>
                  <td className="px-3 py-2.5 text-right font-mono tabular-nums font-medium">
                    {formatBytes(sc.totalBytes, unit)}
                  </td>
                  <td className={`px-4 py-2.5 text-right hidden md:table-cell font-mono ${t.subtle}`}>
                    {formatDurationMs(sc.durationMs)}
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}

interface CleanupHistoryScreenProps {
  t: ThemeTokens;
  unit: ByteUnit;
}

const PAGE_LIMIT = 25;

export function CleanupHistoryScreen({ t, unit }: CleanupHistoryScreenProps) {
  const [history, setHistory] = useState<CleanupOperationRecord[]>([]);
  const [page, setPage] = useState<PageInfo>({ limit: PAGE_LIMIT, offset: 0, total: 0, hasMore: false });
  const [loading, setLoading] = useState(false);

  const load = useCallback(async (offset: number) => {
    setLoading(true);
    try {
      const res = await AppAPI.GetCleanupHistory(PAGE_LIMIT, offset);
      setHistory(res.items || []);
      setPage(res.page);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load(0);
  }, [load]);

  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-lg font-semibold">Cleanup History</h1>
        <p className={`text-xs mt-0.5 ${t.muted}`}>
          Audit log of past Trash moves and permanent deletions.
        </p>
      </div>
      <div className={`rounded-xl border overflow-hidden ${t.card}`}>
        <table className="w-full text-xs">
          <thead className={`text-[10px] uppercase tracking-wider border-b ${t.border} ${t.subtle}`}>
            <tr>
              <th className="text-left px-4 py-2.5">Timestamp</th>
              <th className="text-left px-3 py-2.5">Status</th>
              <th className="text-right px-3 py-2.5 hidden sm:table-cell">Result</th>
              <th className="text-right px-3 py-2.5">Estimated</th>
              <th className="text-right px-4 py-2.5">Recovered</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-white/[0.04]">
            {history.length === 0 ? (
              <tr>
                <td colSpan={5} className={`px-4 py-8 text-center ${t.subtle}`}>
                  {loading ? 'Loading...' : 'No cleanup operations recorded yet.'}
                </td>
              </tr>
            ) : (
              history.map((h) => (
                <tr key={h.id} className={t.hover}>
                  <td className="px-4 py-2.5 font-mono">{formatDateTime(h.startedAt)}</td>
                  <td className="px-3 py-2.5">
                    <span
                      className={`text-[10px] px-2 py-0.5 rounded-full font-medium capitalize ${
                        h.status === 'completed'
                          ? 'bg-emerald-500/15 text-emerald-400'
                          : h.status === 'partial'
                          ? 'bg-amber-500/15 text-amber-400'
                          : 'bg-rose-500/15 text-rose-400'
                      }`}
                    >
                      {h.status}
                    </span>
                  </td>
                  <td className="px-3 py-2.5 text-right hidden sm:table-cell font-mono tabular-nums">
                    {h.succeededCount}/{h.totalItems} ok
                  </td>
                  <td className="px-3 py-2.5 text-right font-mono tabular-nums">
                    {formatBytes(h.estimatedBytes, unit)}
                  </td>
                  <td className="px-4 py-2.5 text-right font-mono tabular-nums">
                    {h.recoveryMeasured ? (
                      <span className="text-emerald-400">
                        {formatBytes(h.recoveredBytes, unit)} <span className="text-[10px]">Measured</span>
                      </span>
                    ) : (
                      <span className="text-amber-400 text-[10px]">Trash / Unmeasured</span>
                    )}
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>

        {page.total > page.limit && (
          <div className={`px-4 py-2.5 border-t flex items-center justify-between text-[11px] ${t.border} ${t.muted}`}>
            <span>
              Showing {page.offset + 1}–{Math.min(page.offset + history.length, page.total)} of {page.total}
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
