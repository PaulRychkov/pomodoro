const scaled = (size, line) => [`calc(${size}px * var(--ts))`, `calc(${line}px * var(--ts))`];

export default {
  content: ["./index.html", "./src/**/*.{ts,tsx}"],
  future: { hoverOnlyWhenSupported: true },
  theme: {
    screens: { wide: "700px" },
    colors: {
      transparent: "transparent",
      current: "currentColor",
      white: "#FFFFFF",
      ink: "#1E293B",
      muted: "#64748B",
      soft: "#475569",
      canvas: "#F8FAFC",
      surface: "#FFFFFF",
      accent: "#007D9C",
      bright: "#00ADD8",
      light: "#5DC9E2",
      tint: "#E6F7FB",
      pressed: "#DBF4FA",
      line: "#E2E8F0",
      fill: "#F1F5F9",
      mist: "#CBD5E1",
      success: "#10B981",
      danger: "#EF4444",
    },
    borderColor: ({ theme }) => ({ ...theme("colors"), DEFAULT: theme("colors.line") }),
    divideColor: ({ theme }) => ({ ...theme("colors"), DEFAULT: theme("colors.line") }),
    fontFamily: {
      sans: ["Inter", "system-ui", "Segoe UI", "sans-serif"],
    },
    fontSize: {
      cap: scaled(12, 16),
      sub: scaled(14, 20),
      body: scaled(16, 24),
      title: scaled(20, 28),
      big: scaled(28, 36),
    },
    fontWeight: { normal: "400", medium: "500", semibold: "600" },
    borderRadius: { none: "0", ctl: "12px", pop: "16px", sheet: "24px", full: "9999px" },
    boxShadow: {
      none: "none",
      float: "0 1px 2px rgba(30,41,59,.06), 0 8px 24px rgba(30,41,59,.12)",
    },
    extend: {
      spacing: { chrome: "var(--chrome)", bar: "56px", nav: "64px" },
      transitionTimingFunction: { DEFAULT: "cubic-bezier(0.2,0,0,1)", std: "cubic-bezier(0.2,0,0,1)" },
      transitionDuration: { DEFAULT: "150ms" },
      maxHeight: { sheet: "60dvh", tall: "86dvh" },
      minHeight: { row: "48px" },
      keyframes: {
        "sheet-in": { from: { transform: "translateY(100%)" }, to: { transform: "translateY(0)" } },
        "fade-in": { from: { opacity: "0" }, to: { opacity: "1" } },
      },
      animation: {
        "sheet-in": "sheet-in 300ms cubic-bezier(0.2,0,0,1)",
        "fade-in": "fade-in 150ms cubic-bezier(0.2,0,0,1)",
      },
    },
  },
  plugins: [],
};
