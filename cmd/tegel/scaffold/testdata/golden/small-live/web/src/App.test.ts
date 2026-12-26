import { render, screen } from "@testing-library/svelte";
import App from "./App.svelte";

test("shows the first page", async () => {
  render(App);
  await screen.findByRole("heading", { name: "pulse" });
});
