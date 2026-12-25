import { countryOptions, currencyOptions } from "./regions";

describe("country and currency options", () => {
  it("names each code and sorts by name", () => {
    const countries = countryOptions("en");
    expect(countries).toContainEqual({ value: "IN", label: "India (IN)" });
    expect(countries.length).toBeGreaterThan(240);
    const labels = countries.map((c) => c.label);
    expect(labels).toEqual([...labels].sort((a, b) => a.localeCompare(b, "en")));
  });

  it("lists currencies by name", () => {
    expect(currencyOptions("en")).toContainEqual({ value: "INR", label: "Indian Rupee (INR)" });
  });

  it("keeps a saved code the browser does not know", () => {
    expect(currencyOptions("en", "XYZ").some((c) => c.value === "XYZ")).toBe(true);
  });
});
