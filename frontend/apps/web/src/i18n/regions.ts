import type { SelectOption } from "@ringi/ui";

// ISO 3166-1 alpha-2 codes. Names come from the browser (Intl.DisplayNames),
// so they follow the interface language without translation files.
const COUNTRY_CODES = (
  "AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ " +
  "CA CC CD CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR " +
  "GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP " +
  "KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT " +
  "MU MV MW MX MY MZ NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY QA RE RO RS RU RW " +
  "SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV SX SY SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA UG " +
  "UM US UY UZ VA VC VE VG VI VN VU WF WS YE YT ZA ZM ZW"
).split(" ");

function displayNames(locale: string, type: "region" | "currency"): Intl.DisplayNames | null {
  try {
    return new Intl.DisplayNames([locale, "en"], { type, fallback: "code" });
  } catch {
    return null;
  }
}

function build(codes: string[], locale: string, type: "region" | "currency", current?: string): SelectOption[] {
  const names = displayNames(locale, type);
  const list = [...codes];
  // Keep a saved value selectable even if this browser does not know it.
  if (current && !list.includes(current)) list.push(current);
  return list
    .map((code) => {
      const name = names?.of(code) ?? code;
      return { value: code, label: name === code ? code : `${name} (${code})` };
    })
    .sort((a, b) => a.label.localeCompare(b.label, locale));
}

export function countryOptions(locale: string, current?: string): SelectOption[] {
  return build(COUNTRY_CODES, locale, "region", current);
}

export function currencyOptions(locale: string, current?: string): SelectOption[] {
  let codes: string[];
  try {
    codes = Intl.supportedValuesOf("currency");
  } catch {
    codes = [];
  }
  return build(codes, locale, "currency", current);
}
