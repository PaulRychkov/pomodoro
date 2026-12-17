import type { HTMLAttributes, ReactNode } from "react";

interface RowProps extends HTMLAttributes<HTMLLIElement> {
  leading?: ReactNode;
  below?: ReactNode;
  selected?: boolean;
  tall?: boolean;
}

export default function Row({ leading, below, selected, tall, className = "", children, ...rest }: RowProps) {
  return (
    <li className={`group ${selected ? "bg-tint" : "bg-surface"} ${className}`} {...rest}>
      <div className="flex items-stretch">
        {leading}
        <div
          className={`flex min-w-0 flex-1 items-center gap-3 border-b border-line pr-4 group-last:border-b-0 wide:pr-6 ${
            tall ? "min-h-14 py-2" : "min-h-12 py-1"
          } ${leading ? "" : "pl-4 wide:pl-6"}`}
        >
          {children}
        </div>
      </div>
      {below}
    </li>
  );
}

export function RowList({ children, className = "", ...rest }: HTMLAttributes<HTMLUListElement>) {
  return (
    <ul className={`border-y border-line bg-surface ${className}`} {...rest}>
      {children}
    </ul>
  );
}
