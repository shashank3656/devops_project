import { useState } from 'react';
import { Button } from '@infragate/ui';

/** A text to copy, with a button that says when it worked. */
export default function CopyText({ text, label, onCopy }: { text: string; label: string; onCopy?: () => void }) {
  const [state, setState] = useState('Copy');
  const copy = () => navigator.clipboard.writeText(text).then(() => { setState('Copied'); onCopy?.(); }, () => setState('Select the text and copy it'));
  return (
    <>
      <pre className="app-check__code" tabIndex={0} aria-label={label}>{text}</pre>
      <div><Button small onClick={() => void copy()}><span role="status">{state}</span></Button></div>
    </>
  );
}
