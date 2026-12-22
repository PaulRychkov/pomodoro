import { BookOpen, ListChecks, Timer, type LucideIcon } from "lucide-react";
import type { Tab } from "../model/useNav";

const DESTINATIONS: { tab: Tab; title: string; icon: LucideIcon; testId: string }[] = [
  { tab: "timer", title: "Таймер", icon: Timer, testId: "nav-timer" },
  { tab: "plan", title: "План", icon: ListChecks, testId: "nav-plan" },
  { tab: "journal", title: "Журнал", icon: BookOpen, testId: "nav-journal" },
];

interface BottomBarProps {
  tab: Tab;
  onChange: (tab: Tab) => void;
}

export default function BottomBar({ tab, onChange }: BottomBarProps) {
  return (
    <nav aria-label="Разделы" className="relative z-20 shrink-0 border-t border-line bg-surface pb-safe">
      <ul className="flex h-nav">
        {DESTINATIONS.map(({ tab: value, title, icon: Icon, testId }) => {
          const chosen = value === tab;
          return (
            <li key={value} className="flex-1">
              <button
                type="button"
                data-testid={testId}
                aria-current={chosen ? "page" : undefined}
                onClick={() => onChange(value)}
                className="focus-ring flex h-full w-full flex-col items-center justify-center gap-1"
              >
                <span className={`flex h-8 w-16 items-center justify-center rounded-full transition-colors duration-150 ${chosen ? "bg-tint" : ""}`}>
                  <Icon size={24} strokeWidth={chosen ? 2.25 : 1.75} aria-hidden className={chosen ? "text-accent" : "text-soft"} />
                </span>
                <span className={`text-cap ${chosen ? "font-semibold text-accent" : "text-soft"}`}>{title}</span>
              </button>
            </li>
          );
        })}
      </ul>
    </nav>
  );
}
