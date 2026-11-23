import type React from 'react';

/**
 * Props for a dialog's backdrop so a click outside the dialog closes it.
 * Only a click that starts and ends on the backdrop counts: selecting text in the dialog and
 * letting go outside it keeps the dialog open.
 */
export function closeOnBackdropClick(onClose: () => void) {
  return {
    onMouseDown: (e: React.MouseEvent<HTMLElement>) => {
      e.currentTarget.dataset.backdropPress = String(e.target === e.currentTarget);
    },
    onClick: (e: React.MouseEvent<HTMLElement>) => {
      if (e.target === e.currentTarget && e.currentTarget.dataset.backdropPress === 'true') onClose();
    },
  };
}
