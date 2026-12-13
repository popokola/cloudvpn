const number = new Intl.NumberFormat('fr-FR', {maximumFractionDigits: 1});
export function volume(bytes) {
  const scale = bytes ? Math.min(5, Math.floor(Math.log10(bytes) / 3)) : 0;
  return number.format(bytes / 1000 ** scale) + ' ' + ['o','Ko','Mo','Go','To','Po'][scale];
}
export function duration(ms) {
  const minutes = Math.floor(ms / 60000);
  if (!minutes) return Math.floor(ms / 1000) + ' s';
  if (minutes < 60) return minutes + ' min';
  return Math.floor(minutes / 60) + ' h ' + String(minutes % 60).padStart(2, '0');
}

export function calendar(period, offset, today = new Date()) {
  const day = period === 'day', year = period === 'year';
  const start = delta => new Date(today.getFullYear() + (year ? delta : 0),
    year ? 0 : today.getMonth() + (period === 'month' ? delta : 0), day ? today.getDate() + delta : 1);
  const from = start(offset), until = start(offset + 1);
  const label = from.toLocaleDateString('fr-FR', {
    year: 'numeric', month: year ? undefined : 'long', day: day ? 'numeric' : undefined
  });
  const count = day ? 24 : year ? 12 : new Date(until - 1).getDate();
  const labels = Array.from({length: count}, (_, i) => day ? i + ' h' : year
    ? new Date(2020, i, 1).toLocaleDateString('fr-FR', {month: 'short'}) : String(i + 1));
  return {from: +from, until: +until, label, labels, period,
    earlier: +from > +today - 400 * 86400000};
}

export function aggregate(rows, range) {
  const points = range.labels.map(label => ({label, received: 0, sent: 0}));
  const totals = {received: 0, sent: 0, observed: 0, protected: 0, vultr: 0, hetzner: 0, linode: 0};
  for (const row of rows) {
    if (row.hour < range.from || row.hour >= range.until) continue;
    const date = new Date(row.hour);
    const i = range.period === 'year' ? date.getMonth() : range.period === 'month' ? date.getDate() - 1 : date.getHours();
    points[i].received += row.received;
    points[i].sent += row.sent;
    for (const key of Object.keys(totals)) totals[key] += row[key] || 0;
  }
  totals.bytes = totals.received + totals.sent;
  totals.unknown = Math.max(0, totals.bytes - totals.vultr - totals.hetzner - totals.linode);
  return {totals, points};
}
