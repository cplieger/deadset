export function withPresets(config: { entry: string }): object {
  return { ...config, presets: ["preset-shared"] };
}
