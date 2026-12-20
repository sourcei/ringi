import { render, screen } from "@testing-library/react";

import { TextField } from "./TextField";

describe("TextField", () => {
  it("links the label and error to the input", () => {
    render(<TextField label="Email" error="Required" />);
    const input = screen.getByLabelText("Email");
    expect(input.getAttribute("aria-invalid")).toBe("true");
    const describedBy = input.getAttribute("aria-describedby");
    expect(describedBy).toBeTruthy();
    expect(document.getElementById(describedBy!)?.textContent).toBe("Required");
  });
});
