export interface ContextLike {
  close(): void;
  state: string;
}

export const env: { ctor: (new () => ContextLike) | undefined } = { ctor: undefined };

export function stop(): void {
  const made = env.ctor === undefined ? undefined : new env.ctor();
  made?.close();
}
