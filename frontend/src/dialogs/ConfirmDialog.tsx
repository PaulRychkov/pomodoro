import Button from "../ui/Button";
import Dialog from "../ui/Dialog";

interface ConfirmDialogProps {
  title: string;
  text: string;
  confirmLabel: string;
  onConfirm: () => void;
  onClose: () => void;
}

export default function ConfirmDialog({ title, text, confirmLabel, onConfirm, onClose }: ConfirmDialogProps) {
  return (
    <Dialog title={title} onClose={onClose} testId="confirm-dialog">
      <p className="mt-2 text-body text-soft wide:text-sub">{text}</p>
      <div className="mt-6 flex flex-col gap-2">
        <Button
          data-testid="confirm-yes"
          variant="danger"
          wide
          onClick={() => {
            onClose();
            onConfirm();
          }}
        >
          {confirmLabel}
        </Button>
        <Button data-testid="confirm-no" wide onClick={onClose}>
          Отмена
        </Button>
      </div>
    </Dialog>
  );
}
