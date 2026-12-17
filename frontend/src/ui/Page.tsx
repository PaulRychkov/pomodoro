import { ArrowLeft } from "lucide-react";
import type { ReactNode } from "react";
import { useBack } from "../back";
import { IconButton } from "./Button";

interface PageProps {
  title: string;
  about?: ReactNode;
  onClose: () => void;
  withBar?: boolean;
  testId?: string;
  children: ReactNode;
}

export default function Page({ title, about, onClose, withBar = true, testId, children }: PageProps) {
  useBack(true, onClose);
  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={title}
      data-testid={testId}
      className="fixed inset-x-0 bottom-0 top-chrome z-30 flex animate-fade-in flex-col bg-canvas"
    >
      {withBar && (
        <div className="shrink-0 border-b border-line bg-surface pt-safe">
          <div className="flex min-h-bar items-center gap-1 px-1">
            <IconButton icon={ArrowLeft} label="Назад" onClick={onClose} data-testid="page-back" />
            <div className="min-w-0 flex-1 py-1">
              <h2 className="truncate text-title font-semibold">{title}</h2>
              {about && <div className="clamp-2 text-sub text-muted">{about}</div>}
            </div>
          </div>
        </div>
      )}
      <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain pb-safe">{children}</div>
    </div>
  );
}
