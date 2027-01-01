export function Module() {
  return () => undefined;
}

export function register(given) {
  return new given.useClass().create();
}
