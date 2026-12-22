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
    <div
      data-testid={testId}
      role="status"
      className={`mx-4 my-2 flex min-h-12 items-center gap-3 rounded-pop border pl-4 pr-1 wide:mx-6 ${
        tone === "danger" ? "border-danger/30 bg-danger/5" : "border-line bg-surface"
      }`}
    >
      <Icon size={20} aria-hidden className={`shrink-0 ${tone === "danger" ? "text-danger" : "text-accent"}`} />
      <p className="min-w-0 flex-1 break-words py-3 text-sub">{children}</p>
      {action}
    </div>
  );
}
