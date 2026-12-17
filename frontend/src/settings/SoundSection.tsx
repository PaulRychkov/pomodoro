import { Play, RotateCcw } from "lucide-react";
import { api, playChime } from "../api";
import { androidHost } from "../lifecycle";
import Button from "../ui/Button";
import { SwitchRow } from "../ui/Fields";
import Row from "../ui/Row";
import Section from "../ui/Section";
import { useForm } from "./FormContext";

export default function SoundSection() {
  const { form, patch } = useForm();
  const pickFile = () => {
    if (androidHost) {
      androidHost.pickSound();
      return;
    }
    api
      .chooseSoundFile()
      .then((path) => {
        if (path) patch({ sound_file: path });
      })
      .catch(() => undefined);
  };
  return (
    <Section id="sound-section" title="Звук">
      <SwitchRow testId="set-sound" label="Сигнал в конце" checked={form.sound_enabled} onChange={(v) => patch({ sound_enabled: v })} />
      <Row tall>
        <div className="min-w-0 flex-1">
          <span className="block text-sub text-muted wide:text-cap">Мелодия</span>
          <span data-testid="set-sound-file" className="block truncate text-body wide:text-sub" title={form.sound_file ?? undefined}>
            {form.sound_file ? form.sound_file : "встроенный сигнал"}
          </span>
        </div>
      </Row>
      <Row>
        <div className="-ml-4 flex flex-wrap gap-1 wide:-ml-6">
          <Button data-testid="set-sound-pick" onClick={pickFile}>
            Выбрать файл
          </Button>
          <Button data-testid="set-sound-reset" icon={RotateCcw} disabled={!form.sound_file} onClick={() => patch({ sound_file: null })}>
            Встроенный
          </Button>
          <Button data-testid="set-sound-test" icon={Play} onClick={() => playChime(form.sound_file)}>
            Проверить
          </Button>
        </div>
      </Row>
    </Section>
  );
}
