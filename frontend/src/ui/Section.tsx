import type { ReactNode } from "react";
import { RowList } from "./Row";

interface SectionProps {
  id?: string;
  title: string;
  hint?: ReactNode;
  testId?: string;
  bare?: boolean;
  children: ReactNode;
}

export default function Section({ id, title, hint, testId, bare, children }: SectionProps) {
  return (
    <section id={id} data-testid={testId} className="pt-6 first:pt-4">
      <h2 className="px-4 text-body font-semibold wide:px-6">{title}</h2>
      {hint && <p className="px-4 pb-1 pt-1 text-sub text-muted wide:px-6">{hint}</p>}
      <div className="pt-2">{bare ? children : <RowList>{children}</RowList>}</div>
    </section>
  );
}
