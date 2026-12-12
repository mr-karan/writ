// The mark is a W of two chevrons: the left in ink, the right in the ochre accent.
export function Wordmark({ className = '' }: { className?: string }) {
  return (
    <span className={`wordmark ${className}`}>
      <svg viewBox="0 0 32 32" width="24" height="24" aria-hidden="true">
        <rect width="32" height="32" rx="7" fill="var(--color-mark-ground)" />
        <rect x="0.75" y="0.75" width="30.5" height="30.5" rx="6.25" fill="none" stroke="var(--color-mark-ring)" strokeWidth="1.5" />
        <path d="M7 10H10L13 16L16 10V16L13 22Z" fill="var(--color-mark-ink)" />
        <path d="M16 10L19 16L22 10H25L19 22L16 16Z" fill="var(--color-mark)" />
      </svg>
      <span>Writ</span>
    </span>
  );
}
