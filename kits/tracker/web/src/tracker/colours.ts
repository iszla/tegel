// Colours for things identified only by an id: the same id always gets the
// same colour, and each one keeps white text readable.
const projectColours = ["#2F6FEB", "#B4447E", "#1D7F6E", "#9A5B12", "#6E44D9", "#B4361F", "#0E7490", "#4D7C0F"];

function hash(s: string): number {
  let h = 0;
  for (const c of s) h = (h * 31 + c.charCodeAt(0)) | 0;
  return Math.abs(h);
}

export const projectColour = (id: string) => projectColours[hash(id) % projectColours.length];
export const avatarClass = (id: string) => `av-${(hash(id) % 5) + 1}`;

export function initials(name: string): string {
  const parts = name.trim().split(/\s+/);
  return ((parts[0]?.[0] ?? "") + (parts.length > 1 ? (parts[parts.length - 1][0] ?? "") : "")).toUpperCase() || "?";
}
