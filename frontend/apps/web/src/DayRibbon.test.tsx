import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import "./i18n";
import { DayRibbon } from "./layout/DayRibbon";
import { initials } from "./layout/initials";

describe("day ribbon", () => {
  it("describes the shift, check-ins and now in words for screen readers", () => {
    render(
      <DayRibbon
        timeZone="Asia/Kolkata"
        now={new Date("2026-12-17T08:05:00Z")}
        shiftStart="2026-12-17T04:00:00Z"
        shiftEnd="2026-12-17T13:00:00Z"
        punches={[{ kind: "in", at: "2026-12-17T04:11:00Z" }]}
      />,
    );
    expect(screen.getByRole("figure")).toHaveTextContent("Shift 09:30 to 18:30. Checked in at 09:41. Now 13:35");
  });

  it("shows a whole day when there is no shift", () => {
    const { container } = render(<DayRibbon timeZone="UTC" now={new Date("2026-12-17T08:05:00Z")} />);
    // 00 to 24 in one-hour ticks.
    expect(container.querySelectorAll(".ribbon__tick")).toHaveLength(25);
    expect(container.querySelector(".ribbon__shift")).toBeNull();
  });
});

describe("initials", () => {
  it("takes the first and last name", () => {
    expect(initials("Priya Raman")).toBe("PR");
    expect(initials("Ana Maria de Souza")).toBe("AS");
    expect(initials("Cher")).toBe("C");
  });
});
