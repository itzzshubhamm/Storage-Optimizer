import { ArrowUpRight, ExternalLink, HardDrive, Layers, Plus } from 'lucide-react';
import type { DriveInfo } from '../../bindings/storage-pilot/internal/drives/models.js';
import type {
  CategoryStat,
  EntryRecord,
  ScanRecord,
} from '../../bindings/storage-pilot/internal/store/models.js';
import { CATEGORY_MAP, getCategoryForExtension, type ThemeTokens } from '../lib/constants';
import { formatBytes, formatDateTime, truncateMiddle, type ByteUnit } from '../lib/format';

interface OverviewScreenProps {
  t: ThemeTokens;
  isDark: boolean;
  unit: ByteUnit;
  drives: DriveInfo[];
  activeScan: ScanRecord | null;
  categoryStats: CategoryStat[];
  topFiles: EntryRecord[];
  reclaimableBytes: number;
  loading: boolean;
  onStartScan: (path: string) => void;
  onFindDuplicates: () => void;
  onCategoryClick: (category: string) => void;
  onViewAllFiles: () => void;
  onReveal: (path: string) => void;
}

export function OverviewScreen({
  t,
  isDark,
  unit,
  drives,
  activeScan,
  categoryStats,
  topFiles,
  reclaimableBytes,
  loading,
  onStartScan,
  onFindDuplicates,
  onCategoryClick,
  onViewAllFiles,
  onReveal,
}: OverviewScreenProps) {
  if (!loading && !activeScan) {
    return (
      <div className="max-w-2xl mx-auto py-12 text-center">
        <div className="w-16 h-16 rounded-2xl bg-[#22D3EE]/12 text-[#22D3EE] flex items-center justify-center mx-auto mb-5">
          <HardDrive className="w-8 h-8" />
        </div>
        <h1 className="text-xl font-semibold">Welcome to StoragePilot</h1>
        <p className={`text-sm mt-2 max-w-md mx-auto ${t.muted}`}>
          Run your first local-first scan to visualize disk usage, find large files and duplicates, and safely clean up space. Zero files leave your device.
        </p>
        <div className="mt-8 grid sm:grid-cols-2 gap-3 text-left">
          {drives.slice(0, 4).map((d) => (
            <div key={d.mountPoint} className={`rounded-xl border p-4 ${t.card}`}>
              <div className="flex items-center justify-between gap-2">
                <span className="font-medium text-sm truncate">{d.name}</span>
                {d.fileSystem && (
                  <span className={`font-mono text-[10px] px-1.5 py-0.5 rounded shrink-0 ${t.badgeBg}`}>
                    {d.fileSystem}
                  </span>
                )}
              </div>
              <div className={`text-xs font-mono mt-1 ${t.subtle}`}>
                {d.accessible
                  ? `${formatBytes(d.usedBytes, unit)} / ${formatBytes(d.totalBytes, unit)}`
                  : 'Offline / Unready'}
              </div>
              <button
                disabled={!d.accessible}
                onClick={() => onStartScan(d.mountPoint)}
                className={`mt-3 w-full py-1.5 rounded-lg text-xs font-semibold ${
                  d.accessible
                    ? 'bg-[#22D3EE] text-slate-950 cursor-pointer'
                    : 'bg-white/10 text-slate-500 cursor-not-allowed'
                }`}
              >
                {d.accessible ? 'Scan Your First Drive' : 'Unavailable'}
              </button>
            </div>
          ))}
        </div>
      </div>
    );
  }

  const totalCategoryBytes = categoryStats.reduce((sum, c) => sum + c.totalBytes, 0);

  return (
    <div className="space-y-5">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold tracking-tight">Storage Overview</h1>
          <p className={`text-xs mt-0.5 ${t.muted}`}>
            Active scan:{' '}
            <span className="font-mono">{activeScan?.rootPath || '—'}</span>
            {activeScan?.startedAt ? ` · ${formatDateTime(activeScan.startedAt)}` : ''}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button
            onClick={onFindDuplicates}
            className={`flex items-center gap-1.5 px-3 py-1.5 rounded-lg border text-xs font-medium ${t.card} ${t.hover} cursor-pointer`}
          >
            <Layers className="w-3.5 h-3.5 text-[#22D3EE]" /> Find Duplicates
          </button>
          <button
            onClick={() => onStartScan(activeScan?.rootPath || drives[0]?.mountPoint || '')}
            disabled={!activeScan && !drives[0]}
            className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-[#22D3EE] text-slate-950 text-xs font-semibold cursor-pointer disabled:opacity-50"
          >
            <Plus className="w-3.5 h-3.5" /> New Scan
          </button>
        </div>
      </div>

      {/* Row 1: Drive Capacity Cards */}
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
        {drives.slice(0, 4).map((d) => {
          const pct = d.totalBytes > 0 ? Math.min(100, Math.round((d.usedBytes / d.totalBytes) * 100)) : 0;
          return (
            <div
              key={d.mountPoint}
              className={`rounded-xl border p-3.5 flex flex-col justify-between ${t.card} ${
                !d.accessible ? 'opacity-65' : ''
              }`}
            >
              <div>
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2 min-w-0">
                    <HardDrive
                      className={`w-4 h-4 shrink-0 ${d.accessible ? 'text-[#22D3EE]' : 'text-amber-400'}`}
                    />
                    <span className="text-xs font-semibold truncate">{d.name}</span>
                  </div>
                  {d.fileSystem && (
                    <span className={`font-mono text-[10px] px-1.5 py-0.5 rounded shrink-0 ${t.badgeBg}`}>
                      {d.fileSystem}
                    </span>
                  )}
                </div>
                <div className={`text-[11px] font-mono truncate mt-0.5 ${t.subtle}`}>{d.mountPoint}</div>

                <div className={`mt-3 h-1.5 rounded-full overflow-hidden ${isDark ? 'bg-white/[0.08]' : 'bg-slate-200'}`}>
                  <div
                    className={`h-full rounded-full ${
                      pct > 85 ? 'bg-rose-400' : pct > 65 ? 'bg-amber-400' : 'bg-[#22D3EE]'
                    }`}
                    style={{ width: `${pct}%` }}
                  />
                </div>
                <div className="mt-1.5 flex items-center justify-between font-mono text-[11px] tabular-nums">
                  <span>{formatBytes(d.usedBytes, unit)}</span>
                  <span className={t.subtle}>{formatBytes(d.freeBytes, unit)} free</span>
                </div>
              </div>

              <button
                disabled={!d.accessible}
                onClick={() => onStartScan(d.mountPoint)}
                className={`mt-3 w-full py-1.5 rounded-lg border text-[11px] font-medium transition-colors ${
                  d.accessible ? `${t.elevated} ${t.hover} cursor-pointer` : 'opacity-50 cursor-not-allowed'
                }`}
              >
                {d.accessible ? 'Scan Drive' : 'Offline / Unready'}
              </button>
            </div>
          );
        })}
      </div>

      {/* Row 2: 4 Active Scan KPIs */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
        {[
          {
            label: 'Total Scanned Size',
            value: formatBytes(activeScan?.totalBytes ?? 0, unit),
            sub: 'Logical file size',
            color: 'text-[#22D3EE]',
          },
          {
            label: 'Total Files',
            value: (activeScan?.totalFiles ?? 0).toLocaleString(),
            sub: 'Indexed locally',
            color: '',
          },
          {
            label: 'Total Folders',
            value: (activeScan?.totalDirs ?? 0).toLocaleString(),
            sub: 'Inspected directories',
            color: '',
          },
          {
            label: 'Reclaimable Space',
            value: formatBytes(reclaimableBytes, unit),
            sub: reclaimableBytes > 0 ? 'From latest duplicate run' : 'Run Duplicates to calculate',
            color: 'text-emerald-400',
          },
        ].map((k) => (
          <div key={k.label} className={`rounded-xl border p-4 ${t.card}`}>
            <div className={`text-[11px] font-medium ${t.muted}`}>{k.label}</div>
            <div className={`text-xl font-semibold font-mono tabular-nums mt-1 ${k.color}`}>{k.value}</div>
            <div className={`text-[10px] mt-1 ${t.subtle}`}>{k.sub}</div>
          </div>
        ))}
      </div>

      {/* Row 3: Two-Column Split */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        {/* Left: Unified Category Breakdown */}
        <div className={`rounded-xl border p-4 ${t.card}`}>
          <div className="flex items-center justify-between mb-3">
            <h2 className="text-sm font-semibold">Unified Capacity Ribbon</h2>
            <span className={`text-[10px] ${t.subtle}`}>Click category to filter</span>
          </div>

          {categoryStats.length === 0 ? (
            <div className={`py-10 text-center text-xs ${t.subtle}`}>
              No category breakdown available for this scan yet.
            </div>
          ) : (
            <>
              <div className="h-3.5 rounded-full overflow-hidden flex gap-0.5 mb-4">
                {categoryStats.map((cb) => {
                  const cat = CATEGORY_MAP[cb.category] || CATEGORY_MAP['Other'];
                  const pct = totalCategoryBytes > 0 ? (cb.totalBytes / totalCategoryBytes) * 100 : 0;
                  if (pct <= 0) return null;
                  return (
                    <button
                      key={cb.category}
                      onClick={() => onCategoryClick(cb.category)}
                      title={`${cat.label}: ${formatBytes(cb.totalBytes, unit)} (${pct.toFixed(1)}%)`}
                      style={{ width: `${Math.max(pct, 0.5)}%`, backgroundColor: cat.color }}
                      className="h-full hover:opacity-80 transition-opacity cursor-pointer"
                    />
                  );
                })}
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-1.5">
                {categoryStats.map((cb) => {
                  const cat = CATEGORY_MAP[cb.category] || CATEGORY_MAP['Other'];
                  const pct = totalCategoryBytes > 0 ? ((cb.totalBytes / totalCategoryBytes) * 100).toFixed(1) : '0.0';
                  return (
                    <button
                      key={cb.category}
                      onClick={() => onCategoryClick(cb.category)}
                      className={`flex items-center justify-between gap-2 px-2 py-1.5 rounded-lg text-left ${t.hover} cursor-pointer`}
                    >
                      <div className="flex items-center gap-2 min-w-0">
                        <span className="w-2.5 h-2.5 rounded-sm shrink-0" style={{ backgroundColor: cat.color }} />
                        <span className="text-xs truncate">{cat.label}</span>
                      </div>
                      <div className="font-mono text-[11px] tabular-nums shrink-0">
                        <span>{formatBytes(cb.totalBytes, unit)}</span>
                        <span className={`ml-1.5 text-[10px] ${t.subtle}`}>{pct}%</span>
                      </div>
                    </button>
                  );
                })}
              </div>
            </>
          )}
        </div>

        {/* Right: Top 5 Largest Files */}
        <div className={`rounded-xl border p-4 ${t.card}`}>
          <div className="flex items-center justify-between mb-3">
            <h2 className="text-sm font-semibold">Top 5 Largest Files</h2>
            <button
              onClick={onViewAllFiles}
              className="text-xs text-[#22D3EE] hover:underline flex items-center gap-1 cursor-pointer"
            >
              View all <ArrowUpRight className="w-3 h-3" />
            </button>
          </div>

          {topFiles.length === 0 ? (
            <div className={`py-10 text-center text-xs ${t.subtle}`}>
              No files indexed in this scan.
            </div>
          ) : (
            <div className="space-y-2">
              {topFiles.slice(0, 5).map((f) => {
                const cat = getCategoryForExtension(f.extension);
                return (
                  <div
                    key={f.id}
                    className={`flex items-center justify-between gap-3 px-2.5 py-2 rounded-lg border ${t.elevated}`}
                  >
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="w-2 h-2 rounded-full shrink-0" style={{ backgroundColor: cat.color }} />
                        <span className="text-xs font-medium truncate">{f.name}</span>
                      </div>
                      <div title={f.absPath} className={`text-[10px] font-mono truncate mt-0.5 ${t.subtle}`}>
                        {truncateMiddle(f.absPath, 44)}
                      </div>
                    </div>
                    <div className="flex items-center gap-2 shrink-0">
                      <span className="font-mono text-xs tabular-nums font-medium">
                        {formatBytes(f.sizeBytes, unit)}
                      </span>
                      <button
                        onClick={() => onReveal(f.absPath)}
                        title="Reveal in File Manager"
                        className={`p-1 rounded ${t.muted} hover:text-[#22D3EE] cursor-pointer`}
                      >
                        <ExternalLink className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
