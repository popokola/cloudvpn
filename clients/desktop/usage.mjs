import {createHash, randomBytes} from 'node:crypto';
import {readFileSync, renameSync, writeFileSync} from 'node:fs';
import {join} from 'node:path';

const hour = 3600000;
const hourOf = ms => Math.floor(ms / hour) * hour;

export class Usage {
  constructor(folder, origin, account, api, enabled) {
    this.api = api;
    this.enabled = enabled;
    const id = createHash('sha256').update(JSON.stringify([origin, account.id || account.email])).digest('hex');
    this.path = join(folder, 'usage-' + id + '.json');
    this.local = {device: randomBytes(16).toString('hex'), hours: {}};
    this.remote = [];
    this.lastRead = 0;
    this.last = Date.now();
    try {
      const data = JSON.parse(readFileSync(this.path, 'utf8'));
      if (!data.hours || !/^[a-f0-9]{32}$/.test(data.device)) throw new Error();
      this.local = data;
      if (enabled) this.prune();
    } catch (error) {
      if (error.code !== 'ENOENT') this.storageError = true;
    }
  }

  // Account for elapsed time only between close samples, excluding sleep and app downtime.
  sample(counters, fresh = false, now = Date.now(), provider) {
    if (!this.enabled) return;
    if (counters && ![counters.received, counters.sent].every(n => Number.isSafeInteger(n) && n >= 0)) return;
    const previous = fresh ? null : this.previous;
    const start = this.last;
    this.last = now;
    this.previous = counters;
    const delta = key => {
      if (!counters) return 0;
      if (fresh) return counters[key];
      return previous ? Math.max(0, counters[key] - previous[key]) : 0;
    };
    const elapsed = now - start;
    const duration = elapsed > 0 && elapsed <= 12000 ? elapsed : 0;
    const received = delta('received'), sent = delta('sent');
    if (!duration && !received && !sent) return;
    const add = (time, ms, rx, tx) => {
      const key = hourOf(time);
      const row = this.local.hours[key] ??= {hour: key, received: 0, sent: 0, observed: 0, protected: 0};
      row.observed = Math.min(hour, row.observed + ms);
      if (previous && counters) row.protected = Math.min(row.observed, row.protected + ms);
      row.received += rx;
      row.sent += tx;
      if (['vultr', 'hetzner', 'linode'].includes(provider)) {
        row[provider] = (row[provider] || 0) + rx + tx;
      }
      row.dirty = true;
    };
    if (duration && hourOf(now) !== hourOf(start)) {
      const before = hourOf(now) - start;
      const rx = Math.round(received * before / duration), tx = Math.round(sent * before / duration);
      add(start, before, rx, tx);
      add(now, duration - before, received - rx, sent - tx);
    } else add(now, duration, received, sent);
  }

  save() {
    if (!this.enabled) return;
    try {
      const temp = this.path + '.tmp';
      writeFileSync(temp, JSON.stringify(this.local), {mode: 0o600});
      renameSync(temp, this.path);
      this.storageError = false;
    } catch { this.storageError = true; }
  }

  prune() {
    const first = hourOf(Date.now()) - 400 * 24 * hour;
    for (const key of Object.keys(this.local.hours)) if (+key < first) delete this.local.hours[key];
  }

  async sync() {
    if (this.uploading || !this.enabled) return;
    this.prune();
    const batch = Object.values(this.local.hours).filter(r => r.dirty).slice(0, 32)
      .map(({dirty, ...row}) => row);
    this.save();
    if (!batch.length) return;
    this.uploading = true;
    try {
      await this.api.sendUsage(this.local.device, batch);
      for (const row of batch) {
        const current = this.local.hours[row.hour];
        if (Object.keys(row).every(key => current?.[key] === row[key])) current.dirty = false;
      }
      this.uploadError = false;
      this.save();
    } catch { this.uploadError = true; }
    finally { this.uploading = false; }
  }

  async snapshot() {
    if (Date.now() - this.lastRead > 60000) {
      this.lastRead = Date.now();
      try {
        this.remote = await this.api.usage(this.local.device);
        this.readError = false;
      } catch { this.readError = true; }
    }
    return {
      rows: [...this.remote, ...Object.values(this.local.hours)],
      enabled: this.enabled,
      warning: this.storageError ? 'Enregistrement local indisponible.' :
        this.uploadError || this.readError ? 'Synchronisation indisponible. Les chiffres peuvent être incomplets.' : ''
    };
  }
}
