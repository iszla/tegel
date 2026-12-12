import { useEffect, useState } from "react";
import { greet } from "./client";

export function App() {
  const [message, setMessage] = useState("…");

  useEffect(() => {
    void greet({ path: { name: "world" } }).then(({ data, error }) => setMessage(data?.message ?? error?.detail ?? "API error"));
  }, []);

  return (
    <main>
      <h1>portal</h1>
      <p>{message}</p>
      <a href="/docs">API docs</a>
    </main>
  );
}
