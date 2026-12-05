package javascript

// viewMixedUnionsRuntime selects the member of a mixed union a value's snapshot matches, or stops naming it.
const viewMixedUnionsRuntime = `
const adamicViewMixedUnionSelect = (snapshot, members, match, expression, declared) => {
 for (let index = 0; index < members.length; index++) {
  const member = members[index];
  if (snapshot.kind === 'unknown' || member.kind !== snapshot.kind) continue;
  if (member.literal && snapshot.value !== member.value) continue;
  if (['object', 'array', 'Map', 'function'].includes(member.kind)) {
   if (!member.contract || match === undefined || !match(member, snapshot)) continue;
  }
  return index;
 }
 const found = snapshot.kind === 'unknown' ? 'unsupported representation' : snapshot.kind;
 panic('field read failed: ' + expression + ' matches no member of ' + declared + '; expected ' + declared + ', found ' + found);
};
`

// MixedUnionRuntime is included by the common dispatcher once its normalized
// field probe and complete member-contract adapter are wired. It never reads a
// field or invokes a getter while testing alternative member kinds.
func MixedUnionRuntime() string { return viewMixedUnionsRuntime }
