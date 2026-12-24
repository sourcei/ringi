import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";

import { api } from "../api/client";
import { unwrap } from "../api/query";

/** The release this server runs, such as "Ringi v1.0.0". */
export function AppVersion({ className = "about" }: { className?: string }) {
  const { t } = useTranslation();
  const q = useQuery({ queryKey: ["about"], queryFn: () => unwrap(api.GET("/about")), staleTime: Infinity, retry: false });
  if (!q.data) return null;
  return <p className={className}>{t("about.version", { version: q.data.version })}</p>;
}
