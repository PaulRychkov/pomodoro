import { ChevronDown, CircleAlert, CircleCheck, CircleHelp, CircleX } from "lucide-react";
import { useState } from "react";
import { useChecks, type PhoneCheck } from "../lifecycle";
import Button from "../ui/Button";
import Row from "../ui/Row";
import Section from "../ui/Section";

function CheckGlyph({ state }: { state: PhoneCheck["state"] }) {
  if (state === "ok") return <CircleCheck size={20} aria-hidden className="shrink-0 text-success" />;
  if (state === "missing") return <CircleX size={20} aria-hidden className="shrink-0 text-danger" />;
  if (state === "warn") return <CircleAlert size={20} aria-hidden className="shrink-0 text-accent" />;
  return <CircleHelp size={20} aria-hidden className="shrink-0 text-muted" />;
}

export default function PhoneChecks() {
  const { checks, fix } = useChecks();
  const [showGranted, setShowGranted] = useState(false);
  if (checks.length === 0) return null;
  const granted = checks.filter((c) => c.state === "ok").length;
  return (
    <Section id="checks-section" testId="checks-section" title="Чтобы телефон не выключал приложение">
      {granted > 0 && (
        <Row tall>
          <button
            type="button"
            aria-expanded={showGranted}
            onClick={() => setShowGranted(!showGranted)}
            className="focus-ring press -ml-4 -mr-4 flex min-h-12 flex-1 items-center gap-3 px-4 text-left"
          >
            <CircleCheck size={20} aria-hidden className="shrink-0 text-success" />
            <span className="min-w-0 flex-1 text-body">Выдано · {granted}</span>
            <ChevronDown size={20} aria-hidden className={`shrink-0 text-muted transition-transform ${showGranted ? "rotate-180" : ""}`} />
          </button>
        </Row>
      )}
      {checks.map((c) => (
        <Row key={c.id} tall hidden={c.state === "ok" && !showGranted} data-testid={"check-" + c.id} data-state={c.state}>
          <span className="self-start pt-1">
            <CheckGlyph state={c.state} />
          </span>
          <div className="min-w-0 flex-1">
            <span className="block text-body wide:text-sub">{c.title}</span>
            <span className="block break-words text-sub text-muted wide:text-cap">{c.detail}</span>
            {c.state !== "ok" && c.action && (
              <Button className="-ml-4 mt-1" onClick={() => fix(c.id)}>
                {c.action}
              </Button>
            )}
          </div>
        </Row>
      ))}
    </Section>
  );
}
