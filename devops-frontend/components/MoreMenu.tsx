import { useEffect, useRef } from 'react';
import type { ReactNode } from 'react';
import { buttonClass } from '@infragate/ui';

/** The actions of a page that people need less often. It closes after a choice, on Escape and on a press outside. */
export default function MoreMenu({ children }: { children: ReactNode }) {
  const menu = useRef<HTMLDetailsElement>(null);
  useEffect(() => {
    const close = () => menu.current?.removeAttribute('open');
    const onPress = (event: PointerEvent) => {
      if (!menu.current?.contains(event.target as Node)) close();
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || !menu.current?.open) return;
      close();
      menu.current.querySelector('summary')?.focus();
    };
    document.addEventListener('pointerdown', onPress);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('pointerdown', onPress);
      document.removeEventListener('keydown', onKey);
    };
  }, []);
  return (
    <details ref={menu} className="incident-queue-more">
      <summary className={buttonClass('secondary')}>More</summary>
      <div
        className="incident-queue-more__panel"
        onClick={(event) => {
          if ((event.target as HTMLElement).closest('button')) menu.current?.removeAttribute('open');
        }}
      >
        {children}
      </div>
    </details>
  );
}
