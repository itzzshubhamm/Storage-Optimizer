import { useCallback, useEffect, useState } from 'react';
import { ChevronDown, ChevronRight, ExternalLink } from 'lucide-react';
import * as AppAPI from '../../bindings/storage-pilot/app/app.js';
import type { Progress as DupProgress } from '../../bindings/storage-pilot/internal/duplicates/models.js';
import type {
  DuplicateGroupMember,
  DuplicateGroupSummary,
  DuplicateRunRecord,
  PageInfo,
} from '../../bindings/storage-pilot/internal/store/models.js';
import type { ThemeTokens } from '../lib/constants';
import { formatBytes, formatDate, minSizeKeyToBytes, type ByteUnit } from '../lib/format';

interface DuplicatesScreenProps {
  t: ThemeTokens;
  isDark: boolean;
  unit: ByteUnit;
  scanId: number | null;
  defaultMinSize: string;
  dupRunning: boolean;
  dupProgress: DupProgress | null;
  onStartDupScan: (minSizeBytes: number) => void;
  onCancelDupScan: () => void;
  onReveal: (path: string) => void;
  onPreviewRemoval: (paths: string[]) => void;
}

const PAGE_LIMIT = 25;

export function DuplicatesScreen({
  t,
  isDark,
  unit,
  scanId,
  defaultMinSize,
  dupRunning,
  dupProgress,
  onStartDupScan,
  onCancelDupScan,
  onReveal,
  onPreviewRemoval,
}: DuplicatesScreenProps) {
  const [minSize, setMinSize] = useState(defaultMinSize);
  const [run, setRun] = useState<DuplicateRunRecord | null>(null);
  const [groups, setGroups] = useState<DuplicateGroupSummary[]>([]);
  const [page, setPage] = useState<PageInfo>({ limit: PAGE_LIMIT, offset: 0, total: 0, hasMore: false });
  const [expandedId, setExpandedId] = useState<number | null>(null);
  const [membersByGroup, setMembersByGroup] = useState<Record<number, DuplicateGroupMember[]>>({});
  const [selectedPaths, setSelectedPaths] = useState<Map<string, number>>(new Map());
  const [loading, setLoading] = useState(false);

  const loadGroups = useCallback(
    async (offset: number) => {
      if (!scanId) return;
      setLoading(true);
      try {
        const res = await AppAPI.GetDuplicateGroups(scanId, 0, PAGE_LIMIT, offset);
        setRun(res.run || null);
        setGroups(res.items || []);
        setPage(res.page);
      } finally {
        setLoading(false);
      }
    },
    [scanId]
  );

  useEffect(() => {
    setExpandedId(null);
    setMembersByGroup({});
    setSelectedPaths(new Map());
    loadGroups(0);
  }, [loadGroups, dupRunning]);

  const toggleExpand = async (groupId: number) => {
    if (expandedId === groupId) {
      setExpandedId(null);
      return;
    }
    setExpandedId(groupId);
    if (!membersByGroup[groupId]) {
      try {
        const details = await AppAPI.GetDuplicateGroupDetails(groupId);
        setMembersByGroup((prev) => ({ ...prev, [groupId]: details.members || [] }));
      } catch {
        // leave empty on error
      }
    }
  };

  const toggleMember = (path: string, sizeBytes: number) => {
    setSelectedPaths((prev) => {
      const next = new Map(prev);
      if (next.has(path)) next.delete(path);
      else next.set(path, sizeBytes);
      return next;
    });
  };

  if (!scanId) {
    return (
      <div className={`rounded-xl border p-10 text-center text-xs ${t.card} ${t.muted}`}>
        No active scan selected. Run a scan first to detect duplicate files.
      </div>
    );
  }

  const totalSelectedBytes = Array.from(selectedPaths.values()).reduce((s, b) => s + b, 0);
  const stage = dupProgress?.stage || (dupRunning ? 'grouping' : 'done');

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold">Duplicate Finder</h1>
          <p className={`text-xs mt-0.5 ${t.muted}`}>
            Duplicates are never removed automatically. We recommend keeping at least one copy.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <select
            value={minSize}
            onChange={(e) => setMinSize(e.target.value)}
            disabled={dupRunning}
            className={`px-2.5 py-1.5 rounded-lg border text-xs outline-none ${t.input}`}
          >
            <option value="0">Any &gt; 0 B</option>
            <option value="1MB">&gt; 1 MB</option>
            <option value="10MB">&gt; 10 MB</option>
            <option value="100MB">&gt; 100 MB</option>
          </select>
          {dupRunning ? (
            <button
              onClick={onCancelDupScan}
              className="px-3.5 py-1.5 rounded-lg bg-rose-500/15 text-rose-400 border border-rose-500/30 text-xs font-semibold cursor-pointer"
            >
              Cancel
            </button>
          ) : (
            <button
              onClick={() => onStartDupScan(minSizeKeyToBytes(minSize))}
              className="px-3.5 py-1.5 rounded-lg bg-[#22D3EE] text-slate-950 text-xs font-semibold cursor-pointer"
            >
              Find Duplicates
            </button>
          )}
        </div>
      </div>

      {/* Stage Stepper */}
      {dupRunning && (
        <div className={`rounded-xl border p-4 space-y-3 ${t.card}`}>
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-2 text-[11px]">
            {[
              ['grouping', '1. Group by size'],
              ['partial_hash', '2. Partial hash 64KB'],
              ['full_hash', '3. Full SHA-256'],
              ['done', '4. Done'],
            ].map(([st, lbl]) => (
              <div
                key={st}
                className={`px-2.5 py-1.5 rounded-lg border text-center font-medium ${
                  stage === st || (stage === 'hashing' && st === 'full_hash')
                    ? 'border-[#22D3EE] text-[#22D3EE] bg-[#22D3EE]/10'
                    : `${t.border} ${t.subtle}`
                }`}
              >
                {lbl}
              </div>
            ))}
          </div>
          {dupProgress && (
            <div className={`flex flex-wrap gap-4 text-[11px] font-mono tabular-nums ${t.muted}`}>
              <span>Sizes: {dupProgress.processedSizes}/{dupProgress.candidateSizes}</span>
              <span>Hashed: {dupProgress.hashedFiles.toLocaleString()}</span>
              <span>Groups: {dupProgress.duplicateGroups}</span>
              <span className="text-emerald-400">Reclaimable: {formatBytes(dupProgress.reclaimableBytes, unit)}</span>
            </div>
          )}
        </div>
      )}

      {/* KPI Strip */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
        {[
          ['Duplicate Groups', String(run?.groupCount ?? 0)],
          ['Total Duplicate Files', String(run?.duplicateFileCount ?? 0)],
          ['Total Duplicate Bytes', formatBytes(run?.totalDupBytes ?? 0, unit)],
          [
            'Reclaimable Space',
            formatBytes(run?.reclaimableBytes ?? 0, unit),
            'Excludes 1 recommended original',
          ],
        ].map(([lbl, val, note]) => (
          <div key={lbl} className={`rounded-xl border p-3.5 ${t.card}`}>
            <div className={`text-[11px] ${t.muted}`}>{lbl}</div>
            <div
              className={`text-lg font-mono font-semibold tabular-nums mt-0.5 ${
                lbl === 'Reclaimable Space' ? 'text-emerald-400' : ''
              }`}
            >
              {val}
            </div>
            {note && <div className={`text-[10px] ${t.subtle}`}>{note}</div>}
          </div>
        ))}
      </div>

      {/* Groups Accordion */}
      {groups.length === 0 ? (
        <div className={`rounded-xl border p-10 text-center text-xs ${t.card} ${t.muted}`}>
          {loading
            ? 'Loading duplicate groups...'
            : run
            ? 'No duplicate files found for this scan.'
            : 'Click "Find Duplicates" to analyze this scan with staged SHA-256 verification.'}
        </div>
      ) : (
        <div className="space-y-2.5">
          {groups.map((g) => {
            const isOpen = expandedId === g.id;
            const members = membersByGroup[g.id] || [];
            return (
              <div key={g.id} className={`rounded-xl border overflow-hidden ${t.card}`}>
                <button
                  onClick={() => toggleExpand(g.id)}
                  className={`w-full px-4 py-3 flex items-center justify-between gap-3 ${t.hover} cursor-pointer`}
                >
                  <div className="flex items-center gap-3 min-w-0">
                    {isOpen ? (
                      <ChevronDown className="w-4 h-4 shrink-0" />
                    ) : (
                      <ChevronRight className="w-4 h-4 shrink-0" />
                    )}
                    <span className="font-mono text-[11px] px-2 py-0.5 rounded bg-white/[0.06] text-slate-300">
                      {g.fullHash.slice(0, 12)}…
                    </span>
                    <span className="text-xs font-mono truncate">{formatBytes(g.sizeBytes, unit)} each</span>
                    <span className={`text-[10px] px-2 py-0.5 rounded-full ${t.badgeBg}`}>
                      {g.fileCount} copies
                    </span>
                  </div>
                  <div className="font-mono text-xs tabular-nums shrink-0">
                    <span className="text-emerald-400 font-semibold">
                      {formatBytes(g.reclaimableBytes, unit)}
                    </span>
                    <span className={`ml-1.5 text-[10px] ${t.subtle}`}>reclaimable</span>
                  </div>
                </button>

                {isOpen && (
                  <div className={`border-t ${t.border} p-3 space-y-2`}>
                    {members.length === 0 ? (
                      <div className={`text-xs px-2 py-2 ${t.subtle}`}>Loading copies...</div>
                    ) : (
                      members.map((m) => (
                        <div
                          key={m.entryId}
                          className={`flex items-center justify-between gap-3 px-3 py-2 rounded-lg border ${t.elevated}`}
                        >
                          <div className="flex items-center gap-2.5 min-w-0">
                            <input
                              type="checkbox"
                              disabled={m.keepRecommended}
                              checked={selectedPaths.has(m.absPath)}
                              onChange={() => toggleMember(m.absPath, g.sizeBytes)}
                            />
                            <div className="min-w-0">
                              <div className="flex items-center gap-2 flex-wrap">
                                <span className="text-xs font-medium truncate">{m.name}</span>
                                {m.keepRecommended && (
                                  <span className="text-[10px] px-1.5 py-0.5 rounded-full bg-emerald-500/15 text-emerald-400 font-medium">
                                    Keep Recommended
                                  </span>
                                )}
                              </div>
                              <div className={`text-[10px] font-mono truncate ${t.subtle}`}>
                                {m.absPath} · {formatDate(m.modifiedAt)}
                              </div>
                            </div>
                          </div>
                          <button
                            onClick={() => onReveal(m.absPath)}
                            title="Reveal in File Manager"
                            className={`p-1 rounded ${t.muted} hover:text-[#22D3EE] cursor-pointer`}
                          >
                            <ExternalLink className="w-3.5 h-3.5" />
                          </button>
                        </div>
                      ))
                    )}
                  </div>
                )}
              </div>
            );
          })}

          {page.total > page.limit && (
            <div className={`flex items-center justify-between text-[11px] pt-1 ${t.muted}`}>
              <span>
                Showing {page.offset + 1}–{Math.min(page.offset + groups.length, page.total)} of {page.total}
              </span>
              <div className="flex gap-1.5">
                <button
                  disabled={page.offset === 0}
                  onClick={() => loadGroups(Math.max(0, page.offset - page.limit))}
                  className={`px-2.5 py-1 rounded border ${t.elevated} disabled:opacity-40 cursor-pointer`}
                >
                  Prev
                </button>
                <button
                  disabled={!page.hasMore}
                  onClick={() => loadGroups(page.offset + page.limit)}
                  className={`px-2.5 py-1 rounded border ${t.elevated} disabled:opacity-40 cursor-pointer`}
                >
                  Next
                </button>
              </div>
            </div>
          )}
        </div>
      )}

      {selectedPaths.size > 0 && (
        <div
          className={`sticky bottom-4 rounded-xl border p-3.5 flex items-center justify-between shadow-2xl ${
            isDark ? 'bg-[#171C2B] border-[#22D3EE]/35' : 'bg-white border-cyan-300'
          }`}
        >
          <div className="text-xs">
            <span className="font-semibold">{selectedPaths.size} duplicate copies</span> selected ·{' '}
            <span className="font-mono text-[#22D3EE]">{formatBytes(totalSelectedBytes, unit)}</span>
          </div>
          <button
            onClick={() => onPreviewRemoval(Array.from(selectedPaths.keys()))}
            className="px-4 py-1.5 rounded-lg bg-[#22D3EE] text-slate-950 text-xs font-semibold cursor-pointer"
          >
            Preview Removal of Selected
          </button>
        </div>
      )}
    </div>
  );
}
