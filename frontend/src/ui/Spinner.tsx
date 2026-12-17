export default function Spinner({ label }: { label?: string }) {
  return (
    <span role="status" className="inline-flex items-center gap-2 text-sub text-muted">
      <span className="h-5 w-5 animate-spin rounded-full border-2 border-mist border-t-accent" aria-hidden />
      {label}
    </span>
  );
}
