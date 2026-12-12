const number = new Intl.NumberFormat('fr-FR', {maximumFractionDigits: 1});
export function volume(bytes) {
  const scale = bytes ? Math.min(5, Math.floor(Math.log10(bytes) / 3)) : 0;
  return number.format(bytes / 1000 ** scale) + ' ' + ['o','Ko','Mo','Go','To','Po'][scale];
}
export function duration(ms) {
  const mins = Math.floor(ms / 60000);
  if (!mins) return Math.floor(ms / 1000) + ' s';
  if (mins < 60) return mins + ' min';
  return Math.floor(mins / 60) + ' h ' + String(mins % 60).padStart(2, '0');
}

export function summarize(rows, period, offset, now = new Date()) {
  const day = period === 'day', year = period === 'year';
  const date = new Date(now.getFullYear() + (year ? offset : 0),
    year ? 0 : now.getMonth() + (period === 'month' ? offset : 0), day ? now.getDate() + offset : 1);
  const title = date.toLocaleDateString('fr-FR', {
    year: 'numeric', month: year ? undefined : 'long', day: day ? 'numeric' : undefined
  });
  const count = day ? 24 : year ? 12 : new Date(date.getFullYear(), date.getMonth() + 1, 0).getDate();
  const totals = () => ({received: 0, sent: 0, observed: 0, protected: 0});
  const total = totals();
  const points = Array.from({length: count}, (_, i) => ({
    ...totals(),
    label: day ? i + ' h' : year ? new Date(2020, i, 1).toLocaleDateString('fr-FR', {month: 'short'}) : String(i + 1)
  }));
  let earlier = false;
  for (const row of rows) {
    const d = new Date(row.hour);
    if (d < date) { earlier = true; continue; }
    if (d.getFullYear() !== date.getFullYear() || (!year && d.getMonth() !== date.getMonth()) ||
        (day && d.getDate() !== date.getDate())) continue;
    const point = points[day ? d.getHours() : year ? d.getMonth() : d.getDate() - 1];
    for (const key of Object.keys(total)) {
      total[key] += row[key];
      point[key] += row[key];
    }
  }
  return {total, points, earlier, title};
}
