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
    <section id={id} data-testid={testId} className="pt-6 first:pt-3">
      <h2 className="px-5 text-body font-semibold wide:px-7">{title}</h2>
      {hint && <p className="px-5 pt-1 text-sub text-muted wide:px-7">{hint}</p>}
      <div className="pt-3">{bare ? children : <RowList>{children}</RowList>}</div>
    </section>
  );
}
