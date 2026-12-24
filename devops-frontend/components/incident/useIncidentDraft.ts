import { useCallback, useEffect, useState } from 'react';
import { readDraft, writeDraft } from '../../lib/incidentEdit';

/** Text that survives a refresh until it is sent. */
export function useIncidentDraft(incidentId: number, name: string): [string, (value: string) => void] {
  const [value, setValue] = useState('');
  useEffect(() => {
    setValue(readDraft(window.sessionStorage, incidentId, name));
  }, [incidentId, name]);
  const update = useCallback(
    (next: string) => {
      setValue(next);
      writeDraft(window.sessionStorage, incidentId, name, next);
    },
    [incidentId, name],
  );
  return [value, update];
}
