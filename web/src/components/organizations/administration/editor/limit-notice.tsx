import { Notice } from '@/components/common';

export function LimitNotice({ max }: { max: number }) {
  return (
    <Notice tone="info">
      You picked {max} people. One change can include at most {max}.
    </Notice>
  );
}
