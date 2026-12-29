export function tagText(name: string, value = ""): string {
  const cleanName = name.trim();
  const cleanValue = value.trim();

  if (!cleanValue) return cleanName;
  if (cleanName.toLocaleLowerCase() === "tags") return cleanValue;

  return cleanName + ": " + cleanValue;
}
