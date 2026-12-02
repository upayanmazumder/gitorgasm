interface Props {
  from: string | null;
  to: string | null;
}

export function PeriodLabel({ from, to }: Props) {
  if (!from || !to) return null;
  return (
    <p className="text-sm wrap-anywhere text-muted-foreground">
      Period: <time dateTime={from}>{new Date(from).toISOString()}</time> to{' '}
      <time dateTime={to}>{new Date(to).toISOString()}</time> (UTC; end exclusive).
    </p>
  );
}
