import {
  createContext,
  useCallback,
  useContext,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { Button, Dialog } from './parts';

export type ConfirmOptions = {
  title: string;
  message: string;
  detailLines?: string[];
  confirmLabel?: string;
  cancelLabel?: string;
  destructive?: boolean;
};

type ConfirmFn = (options: ConfirmOptions) => Promise<boolean>;

const ConfirmContext = createContext<ConfirmFn | null>(null);

export function ConfirmProvider({ children }: { children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const [options, setOptions] = useState<ConfirmOptions | null>(null);
  const resolverRef = useRef<((value: boolean) => void) | undefined>(undefined);
  const confirm = useCallback((opts: ConfirmOptions) => {
    setOptions(opts);
    setOpen(true);
    return new Promise<boolean>((resolve) => {
      resolverRef.current = resolve;
    });
  }, []);

  const close = (value: boolean) => {
    setOpen(false);
    setOptions(null);
    resolverRef.current?.(value);
    resolverRef.current = undefined;
  };

  return (
    <ConfirmContext.Provider value={confirm}>
      {children}
      {open && options ? (
        <Dialog
          alert
          title={options.title}
          describedBy="ig-confirm-message"
          onClose={() => close(false)}
          actions={
            <>
              <Button onClick={() => close(false)}>{options.cancelLabel || 'Cancel'}</Button>
              <Button look={options.destructive ? 'danger' : 'primary'} onClick={() => close(true)}>
                {options.confirmLabel || 'Confirm'}
              </Button>
            </>
          }
        >
          <p id="ig-confirm-message" className="ig-confirm__message">
            {options.message}
          </p>
          {options.detailLines && options.detailLines.length > 0 ? (
            <ul className="ig-confirm__details">
              {options.detailLines.map((line, index) => (
                <li key={`${index}-${line}`}>{line}</li>
              ))}
            </ul>
          ) : null}
        </Dialog>
      ) : null}
    </ConfirmContext.Provider>
  );
}

export function useConfirm(): ConfirmFn {
  const ctx = useContext(ConfirmContext);
  if (!ctx) {
    return (opts) => Promise.resolve(window.confirm(`${opts.title}\n\n${opts.message}`));
  }
  return ctx;
}
