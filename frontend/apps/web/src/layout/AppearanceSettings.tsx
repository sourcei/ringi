import { useTranslation } from "react-i18next";

import { useAuth } from "../auth/AuthProvider";
import { usePalette, type PaletteChoice } from "../theme";
import { PalettePicker } from "./PalettePicker";
import { ThemeSwitch } from "./ThemeSwitch";

/** Theme and colours for this device, shown on the profile page. */
export function AppearanceSettings() {
  const { t } = useTranslation();
  const { session } = useAuth();
  const [palette, setPalette] = usePalette();
  const orgPalette = session?.tenant.palette ?? "slate";
  return (
    <>
      <ThemeSwitch />
      <PalettePicker<PaletteChoice>
        legend={t("palette.label")}
        value={palette}
        onChange={setPalette}
        options={[
          { value: "organisation", preview: orgPalette, label: t("palette.organisation"), hint: t("palette.organisationHint", { name: t(`palette.${orgPalette}`) }) },
          { value: "slate", preview: "slate", label: t("palette.slate"), hint: t("palette.slateHint") },
          { value: "paper", preview: "paper", label: t("palette.paper"), hint: t("palette.paperHint") },
        ]}
      />
      <p className="muted">{t("palette.hint")}</p>
    </>
  );
}
