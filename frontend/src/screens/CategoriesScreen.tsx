import { useState } from 'react';
import type { CategoryStat, ExtensionStat } from '../../bindings/storage-pilot/internal/store/models.js';
import { CATEGORY_MAP, getCategoryForExtension, type ThemeTokens } from '../lib/constants';
import { formatBytes, type ByteUnit } from '../lib/format';

interface CategoriesScreenProps {
  t: ThemeTokens;
  unit: ByteUnit;
  categoryStats: CategoryStat[];
  extensionStats: ExtensionStat[];
  onCategoryClick: (category: string) => void;
  onExtClick: (ext: string) => void;
}

export function CategoriesScreen({
  t,
  unit,
  categoryStats,
  extensionStats,
  onCategoryClick,
  onExtClick,
}: CategoriesScreenProps) {
  const [extSearch, setExtSearch] = useState('');
  const totalBytes = categoryStats.reduce((s, c) => s + c.totalBytes, 0);
  const filteredExt = extensionStats.filter((e) =>
    (e.extension || '(no ext)').toLowerCase().includes(extSearch.toLowerCase())
  );

  return (
    <div className="space-y-5">
      <div>
        <h1 className="text-lg font-semibold">Categories & Extensions</h1>
        <p className={`text-xs mt-0.5 ${t.muted}`}>
          Click any category or extension to jump to Large Files pre-filtered.
        </p>
      </div>

      {/* Category Table */}
      <div className={`rounded-xl border overflow-hidden ${t.card}`}>
        <div className={`px-4 py-3 border-b ${t.border} text-xs font-semibold`}>9 File Categories</div>
        <table className="w-full text-xs">
          <thead className={`text-[10px] uppercase tracking-wider border-b ${t.border} ${t.subtle}`}>
            <tr>
              <th className="text-left px-4 py-2">Category</th>
              <th className="text-right px-4 py-2">Files</th>
              <th className="text-right px-4 py-2">Total Size</th>
              <th className="text-right px-4 py-2">Share</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-white/[0.04]">
            {categoryStats.length === 0 ? (
              <tr>
                <td colSpan={4} className={`px-4 py-6 text-center ${t.subtle}`}>
                  No category statistics available for the selected scan.
                </td>
              </tr>
            ) : (
              categoryStats.map((cb) => {
                const cat = CATEGORY_MAP[cb.category] || CATEGORY_MAP['Other'];
                const pct = totalBytes > 0 ? ((cb.totalBytes / totalBytes) * 100).toFixed(1) : '0.0';
                return (
                  <tr
                    key={cb.category}
                    onClick={() => onCategoryClick(cb.category)}
                    className={`${t.hover} cursor-pointer`}
                  >
                    <td className="px-4 py-2.5 flex items-center gap-2.5 font-medium">
                      <span className="w-2.5 h-2.5 rounded-sm" style={{ backgroundColor: cat.color }} />
                      {cat.label}
                    </td>
                    <td className="px-4 py-2.5 text-right font-mono tabular-nums">
                      {cb.fileCount.toLocaleString()}
                    </td>
                    <td className="px-4 py-2.5 text-right font-mono tabular-nums font-medium">
                      {formatBytes(cb.totalBytes, unit)}
                    </td>
                    <td className="px-4 py-2.5 text-right font-mono tabular-nums text-[#22D3EE]">{pct}%</td>
                  </tr>
                );
              })
            )}
          </tbody>
        </table>
      </div>

      {/* Extensions Table */}
      <div className={`rounded-xl border overflow-hidden ${t.card}`}>
        <div className={`px-4 py-3 border-b ${t.border} flex items-center justify-between gap-3`}>
          <span className="text-xs font-semibold">Extensions Breakdown</span>
          <input
            value={extSearch}
            onChange={(e) => setExtSearch(e.target.value)}
            placeholder="Filter .mp4, .zip..."
            className={`px-2.5 py-1 rounded-lg border text-xs font-mono outline-none w-44 ${t.input}`}
          />
        </div>
        <table className="w-full text-xs">
          <thead className={`text-[10px] uppercase tracking-wider border-b ${t.border} ${t.subtle}`}>
            <tr>
              <th className="text-left px-4 py-2">Extension</th>
              <th className="text-left px-4 py-2">Category</th>
              <th className="text-right px-4 py-2">Files</th>
              <th className="text-right px-4 py-2">Total Size</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-white/[0.04]">
            {filteredExt.length === 0 ? (
              <tr>
                <td colSpan={4} className={`px-4 py-6 text-center ${t.subtle}`}>
                  No matching extensions.
                </td>
              </tr>
            ) : (
              filteredExt.slice(0, 200).map((row) => {
                const cat = getCategoryForExtension(row.extension);
                return (
                  <tr
                    key={row.extension || '__none__'}
                    onClick={() => row.extension && onExtClick(row.extension)}
                    className={`${t.hover} ${row.extension ? 'cursor-pointer' : ''}`}
                  >
                    <td className="px-4 py-2 font-mono font-semibold text-[#22D3EE]">
                      {row.extension || '(no ext)'}
                    </td>
                    <td className={`px-4 py-2 ${t.muted}`}>{cat.label}</td>
                    <td className="px-4 py-2 text-right font-mono tabular-nums">
                      {row.fileCount.toLocaleString()}
                    </td>
                    <td className="px-4 py-2 text-right font-mono tabular-nums">
                      {formatBytes(row.totalBytes, unit)}
                    </td>
                  </tr>
                );
              })
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}
