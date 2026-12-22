import { errorText } from "../format";
import { androidHost, exitCompletely, turnOffPomodoros, type CloseQuestion } from "../lifecycle";
import Button from "../ui/Button";
import Dialog from "../ui/Dialog";

const kept = androidHost ? "Синхронизация помидоров, плана и настроек продолжится в фоне" : "Учёт активности продолжится в фоне";

interface CloseDialogProps {
  question: CloseQuestion;
  onDone: (error?: string) => void;
}

export default function CloseDialog({ question, onDone }: CloseDialogProps) {
  const run = (action: Promise<void>) => action.then(() => onDone()).catch((e) => onDone(errorText(e)));
  const closing = question === "close";
  return (
    <Dialog title={closing ? "Выключить помидоры?" : "Выключить полностью?"} onClose={() => onDone()} testId="close-dialog" question={question}>
      <p className="mt-2 text-body text-soft wide:text-sub">
        {closing
          ? `Помидоры и плашка не появятся, пока не откроешь приложение снова. ${kept}.`
          : "Не будет ни помидоров, ни плашки, ни сбора данных, пока не откроешь приложение снова."}
      </p>
      <div className="mt-6 flex flex-col gap-2">
        {closing && (
          <Button data-testid="close-turn-off" variant="primary" size="large" wide onClick={() => run(turnOffPomodoros())}>
            Выключить помидоры
          </Button>
        )}
        <Button data-testid="close-exit" variant="danger" wide onClick={() => run(exitCompletely())}>
          Выключить полностью
        </Button>
        <Button data-testid="close-cancel" wide onClick={() => onDone()}>
          Отмена
        </Button>
      </div>
    </Dialog>
  );
}
