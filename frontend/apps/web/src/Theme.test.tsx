import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { applyAppearance, setOrganisationPalette, usePalette, useTheme } from "./theme";

const root = () => document.documentElement;

afterEach(() => {
  localStorage.clear();
  delete root().dataset.palette;
  delete root().dataset.theme;
});

describe("appearance", () => {
  it("uses Slate when nothing is known", () => {
    applyAppearance();
    expect(root().dataset.palette).toBe("slate");
    expect(root().dataset.theme).toBeUndefined();
  });

  it("follows the organisation default until this device chooses another", () => {
    const { result } = renderHook(() => usePalette());
    expect(result.current[0]).toBe("organisation");

    act(() => setOrganisationPalette("paper"));
    expect(root().dataset.palette).toBe("paper");

    act(() => result.current[1]("slate"));
    expect(result.current[0]).toBe("slate");
    expect(root().dataset.palette).toBe("slate");

    // A later change of the organisation default does not override the device choice.
    act(() => setOrganisationPalette("paper"));
    expect(root().dataset.palette).toBe("slate");

    act(() => result.current[1]("organisation"));
    expect(root().dataset.palette).toBe("paper");
    expect(localStorage.getItem("ringi.palette")).toBeNull();
  });

  it("remembers light or dark and clears it for system", () => {
    const { result } = renderHook(() => useTheme());
    act(() => result.current[1]("dark"));
    expect(root().dataset.theme).toBe("dark");
    expect(localStorage.getItem("ringi.theme")).toBe("dark");
    act(() => result.current[1]("system"));
    expect(root().dataset.theme).toBeUndefined();
    expect(localStorage.getItem("ringi.theme")).toBeNull();
  });
});
