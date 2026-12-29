export function ClutchIcon({ size = 20, className }: { size?: number; className?: string }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.8}
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
      aria-hidden="true"
    >
      <circle cx="12" cy="12" r="8.6" strokeWidth="1.9" strokeDasharray="6.5 2.5" />
      <circle cx="12" cy="12" r="3" strokeWidth="1.4" />
      <circle cx="12" cy="12" r="1" fill="currentColor" stroke="none" />
      <circle cx="12" cy="7.4" r="0.8" fill="currentColor" stroke="none" />
      <circle cx="12" cy="16.6" r="0.8" fill="currentColor" stroke="none" />
      <circle cx="7.4" cy="12" r="0.8" fill="currentColor" stroke="none" />
      <circle cx="16.6" cy="12" r="0.8" fill="currentColor" stroke="none" />
    </svg>
  );
}
