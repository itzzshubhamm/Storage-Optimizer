export function BrandMark({ className = 'w-7 h-7', spinning = false }: { className?: string; spinning?: boolean }) {
  return (
    <svg
      viewBox="0 0 32 32"
      fill="none"
      className={`${className} ${spinning ? 'animate-spin' : ''}`}
      style={spinning ? { animationDuration: '4s' } : undefined}
    >
      <rect width="32" height="32" rx="8" fill="#0F172A" stroke="#22D3EE" strokeOpacity="0.35" strokeWidth="1.5" />
      <path d="M16 7L24 11.5V20.5L16 25L8 20.5V11.5L16 7Z" stroke="#22D3EE" strokeWidth="1.8" strokeLinejoin="round" />
      <path d="M16 7V16M16 16L24 11.5M16 16L8 11.5" stroke="#14B8A6" strokeWidth="1.4" strokeLinejoin="round" opacity="0.8" />
      <circle cx="16" cy="16" r="2.2" fill="#22D3EE" />
    </svg>
  );
}
