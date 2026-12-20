import { render, screen } from "@testing-library/react";

import { WeekStrip } from "./WeekStrip";

describe("WeekStrip", () => {
  it("shows Monday to Sunday of the current week and marks today", () => {
    // Wednesday 16 December 2026, 22:30 UTC = Thursday 17th in Dubai.
    const now = new Date(Date.UTC(2026, 11, 16, 22, 30));
    render(<WeekStrip date={now} locale="en-GB" timeZone="Asia/Dubai" label="This week" />);
    const days = screen.getByRole("list", { name: "This week" }).querySelectorAll("li");
    expect(days).toHaveLength(7);
    expect(days[0]?.textContent).toMatch(/Monday,? 14 December 2026/);
    const today = Array.from(days).find((d) => d.getAttribute("aria-current") === "date");
    expect(today?.textContent).toMatch(/Thursday,? 17 December 2026/);
  });

  it("uses the organisation's time zone for today", () => {
    const now = new Date(Date.UTC(2026, 11, 16, 22, 30));
    render(<WeekStrip date={now} locale="en-GB" timeZone="America/New_York" label="Week" />);
    const today = screen.getByRole("list").querySelector('[aria-current="date"]');
    expect(today?.textContent).toMatch(/Wednesday,? 16 December 2026/);
  });
});
