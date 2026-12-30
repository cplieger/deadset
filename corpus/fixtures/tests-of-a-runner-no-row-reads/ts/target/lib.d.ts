declare module "chai" {
  export function expect(value: unknown): { toBe(other: unknown): void };
}
