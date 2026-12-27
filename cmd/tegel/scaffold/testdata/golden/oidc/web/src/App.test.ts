import { render, screen } from "@testing-library/svelte";
import App from "./App.svelte";

// In place of the server.
vi.mock("./client", () => ({ greet: async () => ({ data: { message: "Hello, world!" } }) }));

test("shows the first page", async () => {
  render(App);
  await screen.findByRole("heading", { name: "portal" });
  await screen.findByText("Hello, world!");
});
