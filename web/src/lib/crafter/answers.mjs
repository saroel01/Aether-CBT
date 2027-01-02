// The answers of this page name things; Aether CBT stores positions in the order the student
// saw them. q is a question as the page received it, in that same order.

const keyed = {matching: 1, wordBank: 1, selectLists: 1, dragDrop: 1, statementTable: 1, likert: 1};
// The rows that are answered, and what every row can hold.
function grid(q) {
 if (q.type === 'statementTable') return [q.statements, () => q.columns];
 if (q.type === 'likert') return [q.rows, () => q.labels];
 return [q.slots ?? [], s => (q.type === 'selectLists' && s.allowed ? q.options.filter(o => s.allowed.includes(o.id)) : q.options)];
}
const at = (list, id) => (list ?? []).findIndex(x => x.id === id),
 whole = {crop: [0, 0, 10000, 10000], rotation: 0};
// The server turns a point back into the same whole numbers, so nothing is rounded here.
function seen(s, [x, y]) {
 const {crop, rotation} = s ?? whole,
  u = (x - crop[0]) / crop[2],
  v = (y - crop[1]) / crop[3];
 return rotation === 90 ? [1 - v, u] : rotation === 180 ? [1 - u, 1 - v] : rotation === 270 ? [v, 1 - u] : [u, v];
}
function source(s, [u, v]) {
 const {crop, rotation} = s ?? whole,
  [x, y] = rotation === 90 ? [v, 1 - u] : rotation === 180 ? [1 - u, 1 - v] : rotation === 270 ? [1 - v, u] : [u, v];
 return [Math.round(crop[0] + crop[2] * x), Math.round(crop[1] + crop[3] * y)];
}

export function toPositions(q, a = {}) {
 if (keyed[q.type]) {
  const [rows, holds] = grid(q);
  return {slots: rows.map(r => (a.rows?.[r.id] ? at(holds(r), a.rows[r.id]) : -1))};
 }
 switch (q.type) {
  case 'multipleChoice':
  case 'trueFalse':
   return {picks: a.option ? [at(q.options, a.option)] : []};
  case 'multipleResponse':
   return {picks: (a.ids ?? []).map(id => at(q.options, id))};
  case 'sequence':
   return {order: a.confirmed ? a.ids.map(id => at(q.options, id)) : []};
  case 'numeric':
   return q.needsUnit ? {text: a.text ?? '', unit: a.unit ?? ''} : {text: a.text ?? ''};
  case 'fillBlanks':
   return {texts: q.slots.map(s => a.rows?.[s.id] ?? '')};
  case 'hotspot':
   return {points: (a.points ?? (a.point ? [a.point] : [])).map(p => seen(q.spatial, p))};
 }
 return {text: a.text ?? ''};
}
export function fromPositions(q, a) {
 if (!a) return {};
 const id = (list, i) => list?.[i]?.id;
 if (keyed[q.type]) {
  const [rows, holds] = grid(q),
   found = rows.map((r, i) => [r.id, id(holds(r), a.slots?.[i])]).filter(x => x[1]);
  return found.length ? {rows: Object.fromEntries(found)} : {};
 }
 switch (q.type) {
  case 'multipleChoice':
  case 'trueFalse':
   return a.picks?.length ? {option: id(q.options, a.picks[0])} : {};
  case 'multipleResponse':
   return a.picks?.length ? {ids: q.options.filter((_, i) => a.picks.includes(i)).map(o => o.id)} : {};
  case 'sequence':
   return a.order?.length === q.options.length ? {ids: a.order.map(i => id(q.options, i)), confirmed: true} : {};
  case 'fillBlanks': {
   const found = q.slots.map((s, i) => [s.id, a.texts?.[i]]).filter(x => x[1]);
   return found.length ? {rows: Object.fromEntries(found)} : {};
  }
  case 'hotspot': {
   const points = (a.points ?? []).map(p => source(q.spatial, p));
   return !points.length ? {} : q.spatial?.multi ? {points} : {point: points[0]};
  }
 }
 return {...(a.text ? {text: a.text} : {}), ...(a.unit ? {unit: a.unit} : {})};
}
