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
          className={`flex min-w-0 flex-1 items-center gap-3 border-line pr-4 [li:not([hidden])~li>div>&]:border-t ${
            tall ? "min-h-14 py-2" : "min-h-12 py-1"
          } ${leading ? "" : "pl-4"}`}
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
    <ul className={`card mx-4 wide:mx-6 ${className}`} {...rest}>
      {children}
    </ul>
  );
}
