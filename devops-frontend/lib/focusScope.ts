/** Moves to the project control at the top of the page and opens its list where the browser allows it. */
export function focusScope(): void {
  const button = document.querySelector<HTMLButtonElement>('.scope-pick__button[aria-expanded="false"]');
  if (button) {
    button.click();
    return;
  }
  const control = document.querySelector<HTMLSelectElement>('.ig-scope-bar select');
  if (!control) return;
  control.focus();
  try {
    control.showPicker?.();
  } catch {
    // Some browsers only allow the list to open from a direct click. The control still has focus.
  }
}
