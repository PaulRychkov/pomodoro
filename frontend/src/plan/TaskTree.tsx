import { ChevronDown, ChevronRight, FolderTree, ListChecks } from "lucide-react";
import { useState } from "react";
import type { PickerNode, SlotPatch } from "../types";

const INDENT_PX = 16;

function bindingFor(node: PickerNode): SlotPatch {
  if (node.bind_task_id) {
    return { task: { source: node.source || "tasks", external_id: node.bind_task_id, title_snapshot: node.name } };
  }
  return { label: node.name };
}

function nodeHint(node: PickerNode): string {
  if (node.kind === "task") return "Задача — время идёт в неё";
  return node.bind_task_id ? "Тема — время идёт в общую задачу" : "Тема — как метка";
}

interface TreeRowProps {
  node: PickerNode;
  depth: number;
  onPick: (patch: SlotPatch) => void;
}

function TreeRow({ node, depth, onPick }: TreeRowProps) {
  const [open, setOpen] = useState(true);
  const kids = node.children ?? [];
  const hasKids = kids.length > 0;
  const isTask = node.kind === "task";
  return (
    <li>
      <div className="flex items-center" style={{ paddingLeft: depth * INDENT_PX }}>
        <button
          type="button"
          data-testid="picker-toggle"
          aria-label={open ? "Свернуть" : "Развернуть"}
          aria-expanded={hasKids ? open : undefined}
          disabled={!hasKids}
          onClick={() => setOpen((o) => !o)}
          className="focus-ring press flex h-12 w-12 shrink-0 items-center justify-center rounded-ctl text-muted disabled:invisible wide:h-9 wide:w-10"
        >
          {open ? <ChevronDown size={18} aria-hidden /> : <ChevronRight size={18} aria-hidden />}
        </button>
        <button
          type="button"
          data-testid="picker-node"
          data-kind={node.kind}
          data-id={node.bind_task_id || node.id}
          title={nodeHint(node)}
          onClick={() => onPick(bindingFor(node))}
          className="focus-ring press flex min-h-12 min-w-0 flex-1 items-center gap-2 rounded-ctl px-2 text-left wide:min-h-9"
        >
          {isTask ? <ListChecks size={18} aria-hidden className="shrink-0 text-muted" /> : <FolderTree size={18} aria-hidden className="shrink-0 text-muted" />}
          <span className={`min-w-0 flex-1 truncate text-body wide:text-sub ${isTask ? "" : "font-semibold"}`}>{node.name}</span>
          {node.today && <span className="shrink-0 text-cap text-muted">сегодня</span>}
        </button>
      </div>
      {open && hasKids && (
        <ul>
          {kids.map((child) => (
            <TreeRow key={`${child.kind}:${child.id}`} node={child} depth={depth + 1} onPick={onPick} />
          ))}
        </ul>
      )}
    </li>
  );
}

export default function TaskTree({ tree, onPick }: { tree: PickerNode[]; onPick: (patch: SlotPatch) => void }) {
  if (tree.length === 0) {
    return (
      <p data-testid="picker-empty" className="px-4 py-4 text-sub text-muted wide:px-6">
        На сегодня задач нет. Можно задать свою метку.
      </p>
    );
  }
  return (
    <ul className="px-2 wide:px-4">
      {tree.map((node) => (
        <TreeRow key={`${node.kind}:${node.id}`} node={node} depth={0} onPick={onPick} />
      ))}
    </ul>
  );
}
