// The mark is a proofreader's caret, the sign for "a change goes here".
export function Wordmark({ className = '' }: { className?: string }) {
  return (
    <span className={`wordmark ${className}`}>
      <svg viewBox="0 0 32 32" width="24" height="24" aria-hidden="true">
        <rect width="32" height="32" rx="7" fill="var(--color-mark-ground)" />
        <rect x="0.75" y="0.75" width="30.5" height="30.5" rx="6.25" fill="none" stroke="var(--color-mark-ring)" strokeWidth="1.5" />
        <path
          d="M8.5 21.5L16 10.5L23.5 21.5"
          fill="none"
          stroke="var(--color-mark)"
          strokeWidth="3"
          strokeLinecap="square"
          strokeLinejoin="miter"
        />
      </svg>
      <span>Writ</span>
    </span>
  );
}
