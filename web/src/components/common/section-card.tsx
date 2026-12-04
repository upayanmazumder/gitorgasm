import { useId, type ReactNode } from 'react';

import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from '@/components/ui/card';

interface Props {
  title: string;
  description?: string;
  actions?: ReactNode;
  children: ReactNode;
  footer?: ReactNode;
  id?: string;
  headingLevel?: 2 | 3;
  className?: string;
}

export function SectionCard({
  title,
  description,
  actions,
  children,
  footer,
  id,
  headingLevel = 2,
  className,
}: Props) {
  const titleId = useId();
  const Heading = headingLevel === 2 ? 'h2' : 'h3';

  return (
    <Card id={id} aria-labelledby={titleId} role="region" className={className}>
      <CardHeader>
        <CardTitle>
          <Heading id={titleId}>{title}</Heading>
        </CardTitle>
        {description && <CardDescription>{description}</CardDescription>}
        {actions && <CardAction className="flex flex-wrap gap-2">{actions}</CardAction>}
      </CardHeader>
      <CardContent className="min-w-0">{children}</CardContent>
      {footer && <CardFooter className="flex flex-wrap gap-2">{footer}</CardFooter>}
    </Card>
  );
}
