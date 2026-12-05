import { toast } from 'sonner';

import { MascotFigure } from './mascot-figure';

export function celebrate(message: string, description?: string) {
  toast.success(message, {
    description,
    icon: <MascotFigure pose="celebrate" size={40} />,
    classNames: { icon: 'size-10! me-2 self-center' },
  });
}
