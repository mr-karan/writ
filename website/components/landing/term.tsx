import type { ReactNode } from 'react';

/** A terminal block: dark in both themes, with a title bar. */
export function Term({ title, action, children }: { title?: string; action?: ReactNode; children: ReactNode }) {
  return (
    <div className="term">
      {title && (
        <div className="term-bar">
          <span>{title}</span>
          {action}
        </div>
      )}
      {children}
    </div>
  );
}
