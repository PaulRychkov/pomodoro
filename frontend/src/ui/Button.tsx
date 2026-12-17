import type { LucideIcon } from "lucide-react";
import type { ButtonHTMLAttributes } from "react";

type Variant = "primary" | "tonal" | "text" | "danger";

const looks: Record<Variant, string> = {
  primary: "bg-accent text-white hover:opacity-90 active:opacity-80 disabled:bg-fill disabled:text-muted",
  tonal: "bg-tint text-ink hover:bg-pressed active:bg-pressed disabled:bg-fill disabled:text-muted",
  text: "text-accent press disabled:text-muted",
  danger: "text-ink press disabled:text-muted",
};

const iconTones: Record<Variant, string> = {
  primary: "",
  tonal: "text-accent",
  text: "",
  danger: "text-danger",
};

const sizes = {
  regular: "min-h-12 px-4 text-sub font-medium wide:min-h-9",
  large: "min-h-14 px-6 text-body font-semibold wide:min-h-12",
};

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: Variant;
  size?: keyof typeof sizes;
  icon?: LucideIcon;
  wide?: boolean;
}

export default function Button({
  variant = "text",
  size = "regular",
  icon: Icon,
  wide,
  className = "",
  children,
  type = "button",
  ...rest
}: ButtonProps) {
  return (
    <button
      type={type}
      className={`focus-ring inline-flex items-center justify-center gap-2 rounded-ctl transition-colors duration-100 disabled:pointer-events-none ${sizes[size]} ${looks[variant]} ${wide ? "w-full" : ""} ${className}`}
      {...rest}
    >
      {Icon && <Icon size={size === "large" ? 22 : 18} aria-hidden className={`shrink-0 ${iconTones[variant]}`} />}
      {children}
    </button>
  );
}

interface IconButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  icon: LucideIcon;
  label: string;
  active?: boolean;
  dense?: boolean;
}

export function IconButton({ icon: Icon, label, active, dense, className = "", type = "button", ...rest }: IconButtonProps) {
  const box = dense ? "h-9 w-9" : "h-12 w-12 wide:h-9 wide:w-9";
  const glyph = dense ? "h-5 w-5" : "h-6 w-6 wide:h-5 wide:w-5";
  return (
    <button
      type={type}
      aria-label={label}
      title={label}
      aria-pressed={active}
      className={`focus-ring press inline-flex shrink-0 items-center justify-center rounded-ctl text-ink disabled:pointer-events-none disabled:text-muted ${box} ${active ? "bg-tint" : ""} ${className}`}
      {...rest}
    >
      <Icon aria-hidden className={`${glyph} ${active ? "text-accent" : ""}`} />
    </button>
  );
}
