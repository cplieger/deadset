declare module "chai" {
  export function expect(value: unknown): { toBe(other: unknown): void };
}
declare function describe(name: string, body: () => void): void;
