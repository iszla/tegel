import { createContext } from "svelte";
import type { Me } from "./api";

// The signed-in writer, for the pages.
export const [getMe, setMe] = createContext<() => Me>();
