import { toast } from 'sonner';

import { MascotFigure } from './mascot-figure';

export function celebrate(message: string, description?: string) {
  toast.success(message, { description, icon: <MascotFigure pose="celebrate" size={32} /> });
}
