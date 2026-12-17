import type { ReactNode } from "react";

interface PaneProps {
  active: boolean;
  testId?: string;
  children: ReactNode;
}

export default function Pane({ active, testId, children }: PaneProps) {
  return (
    <div hidden={!active} data-testid={testId} className="h-full overflow-y-auto overscroll-contain">
      {children}
    </div>
  );
}
