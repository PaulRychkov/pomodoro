import { TriangleAlert } from "lucide-react";
import { useApp } from "../model/AppModel";
import Button from "../ui/Button";
import Notice from "../ui/Notice";

export default function ActionError() {
  const { actionError, dismissActionError } = useApp();
  if (!actionError) return null;
  return (
    <Notice
      icon={TriangleAlert}
      tone="danger"
      testId="app-error"
      action={
        <Button className="shrink-0" onClick={dismissActionError}>
          Скрыть
        </Button>
      }
    >
      <span className="break-words">{actionError}</span>
    </Notice>
  );
}
