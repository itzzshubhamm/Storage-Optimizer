import {
  FileImage,
  FileVideo,
  FileAudio,
  FileText,
  FileArchive,
  FileCode,
  Cpu,
  Settings,
  File,
} from 'lucide-react';
import type { ComponentType } from 'react';

export interface CategoryMeta {
  id: string; // Exact backend category string from internal/store/categories.go
  label: string;
  color: string;
  icon: ComponentType<{ className?: string; style?: React.CSSProperties }>;
}

export const CATEGORIES: CategoryMeta[] = [
  { id: 'Images', label: 'Images', color: '#38BDF8', icon: FileImage },
  { id: 'Videos', label: 'Videos', color: '#A78BFA', icon: FileVideo },
  { id: 'Audio', label: 'Audio', color: '#F472B6', icon: FileAudio },
  { id: 'Documents', label: 'Documents', color: '#34D399', icon: FileText },
  { id: 'Archives', label: 'Archives', color: '#FBBF24', icon: FileArchive },
  { id: 'Code and development', label: 'Code & development', color: '#22D3EE', icon: FileCode },
  { id: 'Applications and executables', label: 'Applications & executables', color: '#FB923C', icon: Cpu },
  { id: 'System and miscellaneous', label: 'System & miscellaneous', color: '#94A3B8', icon: Settings },
  { id: 'Other', label: 'Other', color: '#64748B', icon: File },
];

export const CATEGORY_MAP: Record<string, CategoryMeta> = Object.fromEntries(
  CATEGORIES.map((c) => [c.id, c])
);

// Lightweight client-side extension->color hint for Explorer/File Finder rows
const EXT_CATEGORY_MAP: Record<string, string> = {
  '.jpg': 'Images', '.jpeg': 'Images', '.png': 'Images', '.gif': 'Images', '.webp': 'Images',
  '.bmp': 'Images', '.tiff': 'Images', '.tif': 'Images', '.svg': 'Images', '.ico': 'Images',
  '.heic': 'Images', '.heif': 'Images', '.avif': 'Images', '.raw': 'Images', '.cr2': 'Images',
  '.nef': 'Images', '.dng': 'Images', '.psd': 'Images',
  '.mp4': 'Videos', '.mkv': 'Videos', '.mov': 'Videos', '.avi': 'Videos', '.wmv': 'Videos',
  '.flv': 'Videos', '.webm': 'Videos', '.m4v': 'Videos', '.mpg': 'Videos', '.mpeg': 'Videos',
  '.3gp': 'Videos', '.m2ts': 'Videos', '.mts': 'Videos', '.vob': 'Videos',
  '.mp3': 'Audio', '.wav': 'Audio', '.flac': 'Audio', '.aac': 'Audio', '.ogg': 'Audio',
  '.opus': 'Audio', '.m4a': 'Audio', '.wma': 'Audio', '.aiff': 'Audio', '.mid': 'Audio', '.midi': 'Audio',
  '.pdf': 'Documents', '.doc': 'Documents', '.docx': 'Documents', '.xls': 'Documents', '.xlsx': 'Documents',
  '.ppt': 'Documents', '.pptx': 'Documents', '.odt': 'Documents', '.ods': 'Documents', '.odp': 'Documents',
  '.txt': 'Documents', '.rtf': 'Documents', '.md': 'Documents', '.csv': 'Documents', '.tsv': 'Documents',
  '.epub': 'Documents', '.mobi': 'Documents', '.tex': 'Documents', '.pages': 'Documents', '.numbers': 'Documents', '.key': 'Documents',
  '.zip': 'Archives', '.rar': 'Archives', '.7z': 'Archives', '.tar': 'Archives', '.gz': 'Archives',
  '.tgz': 'Archives', '.bz2': 'Archives', '.xz': 'Archives', '.zst': 'Archives', '.iso': 'Archives', '.cab': 'Archives',
  '.go': 'Code and development', '.js': 'Code and development', '.mjs': 'Code and development', '.cjs': 'Code and development',
  '.jsx': 'Code and development', '.tsx': 'Code and development', '.ts': 'Code and development', '.py': 'Code and development',
  '.java': 'Code and development', '.kt': 'Code and development', '.c': 'Code and development', '.h': 'Code and development',
  '.cpp': 'Code and development', '.cc': 'Code and development', '.hpp': 'Code and development', '.cs': 'Code and development',
  '.rs': 'Code and development', '.rb': 'Code and development', '.php': 'Code and development', '.swift': 'Code and development',
  '.html': 'Code and development', '.css': 'Code and development', '.scss': 'Code and development', '.json': 'Code and development',
  '.yaml': 'Code and development', '.yml': 'Code and development', '.toml': 'Code and development', '.xml': 'Code and development',
  '.sql': 'Code and development', '.sh': 'Code and development', '.ps1': 'Code and development', '.bat': 'Code and development',
  '.exe': 'Applications and executables', '.msi': 'Applications and executables', '.msix': 'Applications and executables',
  '.appx': 'Applications and executables', '.dmg': 'Applications and executables', '.pkg': 'Applications and executables',
  '.app': 'Applications and executables', '.deb': 'Applications and executables', '.rpm': 'Applications and executables',
  '.appimage': 'Applications and executables', '.apk': 'Applications and executables', '.jar': 'Applications and executables',
  '.bin': 'Applications and executables',
  '.dll': 'System and miscellaneous', '.sys': 'System and miscellaneous', '.drv': 'System and miscellaneous',
  '.so': 'System and miscellaneous', '.dylib': 'System and miscellaneous', '.log': 'System and miscellaneous',
  '.tmp': 'System and miscellaneous', '.temp': 'System and miscellaneous', '.cache': 'System and miscellaneous',
  '.bak': 'System and miscellaneous', '.dmp': 'System and miscellaneous', '.dat': 'System and miscellaneous',
  '.ini': 'System and miscellaneous', '.cfg': 'System and miscellaneous', '.db': 'System and miscellaneous',
  '.sqlite': 'System and miscellaneous', '.sqlite3': 'System and miscellaneous',
};

export function getCategoryForExtension(ext?: string): CategoryMeta {
  if (!ext) return CATEGORY_MAP['Other'];
  const key = ext.startsWith('.') ? ext.toLowerCase() : `.${ext.toLowerCase()}`;
  const catId = EXT_CATEGORY_MAP[key] || 'Other';
  return CATEGORY_MAP[catId] || CATEGORY_MAP['Other'];
}

export interface ThemeTokens {
  canvas: string;
  card: string;
  elevated: string;
  sidebar: string;
  topbar: string;
  muted: string;
  subtle: string;
  border: string;
  hover: string;
  input: string;
  badgeBg: string;
}

export function buildThemeTokens(isDark: boolean): ThemeTokens {
  return {
    canvas: isDark ? 'bg-[#090B12] text-slate-100' : 'bg-[#F8FAFC] text-slate-900',
    card: isDark ? 'bg-[#101420] border-white/[0.07]' : 'bg-white border-slate-200/80 shadow-sm',
    elevated: isDark ? 'bg-[#171C2B] border-white/[0.08]' : 'bg-[#F1F5F9] border-slate-200',
    sidebar: isDark ? 'bg-[#0C0F18] border-white/[0.07]' : 'bg-white border-slate-200',
    topbar: isDark ? 'bg-[#090B12]/85 border-white/[0.07]' : 'bg-white/85 border-slate-200',
    muted: isDark ? 'text-slate-400' : 'text-slate-500',
    subtle: isDark ? 'text-slate-500' : 'text-slate-400',
    border: isDark ? 'border-white/[0.07]' : 'border-slate-200/80',
    hover: isDark ? 'hover:bg-white/[0.04]' : 'hover:bg-slate-100/80',
    input: isDark
      ? 'bg-[#0B0E17] border-white/[0.1] text-slate-100 placeholder-slate-500 focus:border-[#22D3EE]'
      : 'bg-white border-slate-300 text-slate-900 placeholder-slate-400 focus:border-[#0891B2]',
    badgeBg: isDark ? 'bg-white/[0.06] text-slate-300' : 'bg-slate-100 text-slate-700',
  };
}
