export type Scope = { environment: string; cluster?: string; namespace?: string; business?: string };

const scopeKey = (scope: Scope): string => JSON.stringify(
  [scope.environment, scope.cluster ?? "", scope.business ?? "", scope.namespace ?? ""],
);

export function scopeDifference(before: Scope[], after: Scope[]) {
  const previous = new Set(before.map(scopeKey));
  const next = new Set(after.map(scopeKey));
  return {
    added: [...new Map(after.map((scope) => [scopeKey(scope), scope])).entries()]
      .filter(([key]) => !previous.has(key)).map(([, scope]) => scope),
    removed: before.filter((scope) => !next.has(scopeKey(scope))),
  };
}

/** Compute the preview counts once, deduplicating direct and inherited access per account. */
export function roleReferenceIndex(users: {
  roles: string[] | null; groups: string[] | null;
}[], groups: { id: string; roles: string[] | null }[]) {
  const counts = new Map<string, { direct: number; groups: number; affected: number }>();
  const references = (id: string) => {
    let value = counts.get(id);
    if (!value) {
      value = { direct: 0, groups: 0, affected: 0 };
      counts.set(id, value);
    }
    return value;
  };
  const groupRoles = new Map(groups.map(group => [group.id, new Set(group.roles)]));
  for (const roles of groupRoles.values()) {
    for (const role of roles) references(role).groups++;
  }
  for (const user of users) {
    const affected = new Set(user.roles);
    for (const role of affected) references(role).direct++;
    for (const group of user.groups ?? []) {
      for (const role of groupRoles.get(group) ?? []) affected.add(role);
    }
    for (const role of affected) references(role).affected++;
  }
  return references;
}
