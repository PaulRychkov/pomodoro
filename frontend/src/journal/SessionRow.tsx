import { Pencil } from "lucide-react";
import { creditLabel, formatDuration } from "../credit";
import { clockOf } from "../format";
import type { Binding, Session } from "../types";
import { IconButton } from "../ui/Button";
import Row from "../ui/Row";
import BindingPicker from "./BindingPicker";
import { bindingText, creditOf, focusSeconds, outcomeNote } from "./sessionFacts";

interface SessionRowProps {
  session: Session;
  editing: boolean;
  onToggle: () => void;
  onSave: (binding: Binding) => void;
}

export default function SessionRow({ session, editing, onToggle, onSave }: SessionRowProps) {
  const credit = creditOf(session);
  return (
    <Row
      tall
      data-testid="session-row"
      data-id={session.id}
      data-outcome={session.outcome ?? ""}
      leading={
        <span data-testid="session-time" className="w-[4.5rem] shrink-0 py-3 pl-4 text-sub font-medium text-muted">
          {clockOf(session.started_at)}
        </span>
      }
      below={
        editing && (
          <div data-testid="session-relabel-panel" className="border-t border-line bg-canvas px-4 pb-4 pt-3">
            <BindingPicker onChange={onSave} />
          </div>
        )
      }
    >
      <div className="min-w-0 flex-1">
        <p data-testid="session-title" className="clamp-2 break-words text-body wide:text-sub">
          {bindingText(session)}
        </p>
        <p className="truncate text-sub text-muted wide:text-cap">
          фокус <span data-testid="session-duration" title="Точное время фокуса без пауз">{formatDuration(focusSeconds(session))}</span> · засчитано{" "}
          <span data-testid="session-credit" data-twelfths={credit} title="Засчитано помидоров">{creditLabel(credit)}</span>
          {outcomeNote(session.outcome)}
        </p>
      </div>
      <IconButton
        data-testid="session-relabel"
        icon={Pencil}
        label="Изменить привязку"
        quiet
        active={editing}
        aria-expanded={editing}
        className="-mr-3"
        onClick={onToggle}
      />
    </Row>
  );
}
