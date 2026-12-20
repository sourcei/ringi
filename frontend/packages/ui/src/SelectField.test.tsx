import { render, screen } from "@testing-library/react";

import { CheckboxField } from "./CheckboxField";
import { SelectField } from "./SelectField";

describe("SelectField", () => {
  it("labels the select and links its error", () => {
    render(<SelectField label="Company" placeholder="Choose" options={[{ value: "a", label: "Acme" }]} error="Required" />);
    const select = screen.getByLabelText("Company");
    expect(select.getAttribute("aria-invalid")).toBe("true");
    expect(screen.getByRole("option", { name: "Acme" })).toBeTruthy();
    expect(document.getElementById(select.getAttribute("aria-describedby")!)?.textContent).toBe("Required");
  });
});

describe("CheckboxField", () => {
  it("is labelled", () => {
    render(<CheckboxField label="Optional holiday" />);
    expect(screen.getByLabelText("Optional holiday").getAttribute("type")).toBe("checkbox");
  });
});
