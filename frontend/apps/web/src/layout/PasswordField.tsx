import { TextField, type TextFieldProps } from "@ringi/ui";
import { useId, useState } from "react";
import { useTranslation } from "react-i18next";

/** A password box with a Show/Hide button, so people can check what they typed. */
export function PasswordField(props: Omit<TextFieldProps, "type" | "trailing">) {
  const { t } = useTranslation();
  const [shown, setShown] = useState(false);
  const generated = useId();
  const id = props.id ?? generated;
  return (
    <TextField
      {...props}
      id={id}
      type={shown ? "text" : "password"}
      autoCapitalize="off"
      autoCorrect="off"
      spellCheck={false}
      trailing={
        <button
          type="button"
          className="field-reveal"
          aria-controls={id}
          aria-pressed={shown}
          aria-label={t("password.show")}
          onClick={() => setShown((s) => !s)}
        >
          {shown ? t("password.hideShort") : t("password.showShort")}
        </button>
      }
    />
  );
}
