import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

interface NoticeProps {
  icon: LucideIcon;
  tone?: "danger" | "plain";
  testId?: string;
  action?: ReactNode;
  children: ReactNode;
}

export default function Notice({ icon: Icon, tone = "plain", testId, action, children }: NoticeProps) {
  return (
    <div data-testid={testId} role="status" className="flex min-h-10 items-center gap-2 border-b border-line bg-surface pl-4 pr-1 wide:pl-6">
      <Icon size={18} aria-hidden className={`shrink-0 ${tone === "danger" ? "text-danger" : "text-accent"}`} />
      <p className="min-w-0 flex-1 py-2 text-sub">{children}</p>
      {action}
    </div>
  );
}
