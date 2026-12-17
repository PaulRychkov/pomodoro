import type { ReactNode } from "react";
import { useWide } from "../hooks/useMedia";
import Page from "./Page";
import Sheet from "./Sheet";

interface SurfaceProps {
  title: string;
  onClose: () => void;
  children: ReactNode;
}

export default function Surface({ title, onClose, children }: SurfaceProps) {
  const wide = useWide();
  if (wide) {
    return (
      <Sheet title={title} onClose={onClose} tall>
        {children}
      </Sheet>
    );
  }
  return (
    <Page title={title} onClose={onClose}>
      {children}
    </Page>
  );
}
