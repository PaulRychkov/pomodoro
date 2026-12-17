import type { CSSProperties, ReactNode } from "react";
import { isDesktop } from "../api";
import { useWide } from "../hooks/useMedia";
import { useApp } from "../model/AppModel";
import SettingsScreen from "../screens/SettingsScreen";
import CompactLayout from "./CompactLayout";
import TitleBar from "./TitleBar";
import WideLayout from "./WideLayout";

const TITLE_BAR_HEIGHT = "40px";

export default function Shell({ dialog }: { dialog: ReactNode }) {
  const wide = useWide();
  const { nav } = useApp();
  const hasTitleBar = wide || isDesktop;
  const style = { "--chrome": hasTitleBar ? TITLE_BAR_HEIGHT : "0px" } as CSSProperties;
  return (
    <div className="flex h-full flex-col" style={style}>
      {dialog}
      {hasTitleBar && <TitleBar />}
      {wide ? <WideLayout /> : <CompactLayout />}
      {nav.settingsOpen && <SettingsScreen />}
    </div>
  );
}
