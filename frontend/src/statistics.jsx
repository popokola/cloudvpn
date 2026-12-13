import {useEffect, useState} from 'react';
import {useQuery} from './state';
import {providerNames} from './pages';
import {Button, ButtonGroup, Card, Table, TableHeader, TableBody, TableRow, TableHead, TableCell} from './ui';
import {aggregate, calendar, duration, volume} from './usage';

const percent = new Intl.NumberFormat('fr-FR', {style: 'percent', maximumFractionDigits: 1});
const periods = {day: 'Jour', month: 'Mois', year: 'Année'};

function Traffic({points, totals, period}) {
  const [selected, select] = useState(null);
  const point = points[selected];
  const peak = Math.max(...points.map(p => p.sent + p.received));
  const step = period === 'day' ? 4 : period === 'month' ? 5 : 2;
  const detail = p => p.label + ' · ' + volume(p.received) + ' reçus · ' + volume(p.sent) + ' envoyés';
  return <Card className="panel traffic">
    <h2>Trafic VPN</h2>
    <div className="traffic-summary">
      <strong className="usage-value">{volume(totals.bytes)}</strong>
      <span>Reçu <b>{volume(totals.received)}</b></span>
      <span>Envoyé <b>{volume(totals.sent)}</b></span>
    </div>
    <p className="muted" aria-live="polite">{point ? detail(point) : peak
      ? 'Pic de trafic · ' + volume(peak) : 'Aucun transfert enregistré sur cette période.'}</p>
    <div className="traffic-plot" onMouseLeave={() => select(null)}>
      {points.map((p,i) => <button key={i} type="button" aria-label={detail(p)}
        onMouseEnter={() => select(i)} onClick={() => select(i)} onFocus={() => select(i)} onBlur={() => select(null)}>
        <span className="traffic-bar">
          <i style={{height: (peak ? p.sent / peak * 100 : 0) + '%'}}/>
          <i style={{height: (peak ? p.received / peak * 100 : 0) + '%'}}/>
        </span>
        <span>{i % step === 0 && (period !== 'month' || i + 2 < points.length) ? p.label : ''}</span>
      </button>)}
    </div>
  </Card>;
}

function Coverage({totals}) {
  const ratio = totals.observed ? totals.protected / totals.observed : 0;
  return <Card className="panel coverage-panel">
    <h2>Temps sous VPN</h2>
    <strong className="usage-value">{totals.observed ? duration(totals.protected) : '—'}</strong>
    <p>{totals.observed ? <><b>{percent.format(ratio)}</b> sur {duration(totals.observed)} de suivi</> : 'Aucune durée mesurée'}</p>
    <progress value={ratio} max="1" aria-label="Part du temps sous VPN"/>
    <p className="muted">Part du temps suivi avec une connexion WireGuard confirmée. Les durées s’additionnent sur les appareils suivis.</p>
  </Card>;
}

function Providers({totals}) {
  const names = {...providerNames, ...(totals.unknown && {unknown: 'Non attribué'})};
  return <Card className="panel provider-usage">
    <h2>Trafic par fournisseur</h2>
    <p className="muted">Données reçues et envoyées</p>
    {Object.entries(names).sort(([a],[b]) => totals[b] - totals[a]).map(([key,name]) => {
      const ratio = totals.bytes ? totals[key] / totals.bytes : 0;
      return <div key={key}>
        <div><strong>{name}</strong><span>{volume(totals[key])}</span><span className="muted">{percent.format(ratio)}</span></div>
        <progress value={ratio} max="1" aria-label={name}/>
      </div>;
    })}
    {totals.unknown > 0 && <p className="muted">Les anciennes mesures sans fournisseur restent incluses dans le total.</p>}
  </Card>;
}

function Ranking({users}) {
  return <Card className="panel traffic-ranking">
    <h2>Top 10 des utilisateurs</h2>
    <p className="muted">Par volume de trafic VPN</p>
    {!users.length ? <p className="muted">Aucun trafic enregistré.</p> : <Table aria-label="Utilisateurs par volume de trafic">
      <TableHeader><TableRow>{['Rang','Compte','Reçu','Envoyé','Total'].map(label =>
        <TableHead key={label}>{label}</TableHead>)}</TableRow></TableHeader>
      <TableBody>{users.map((user,i) => <TableRow key={user.email}>
        <TableCell>{i+1}</TableCell><TableCell>{user.email}</TableCell>
        <TableCell>{volume(user.received)}</TableCell><TableCell>{volume(user.sent)}</TableCell>
        <TableCell><strong>{volume(user.received + user.sent)}</strong></TableCell>
      </TableRow>)}</TableBody>
    </Table>}
  </Card>;
}

export function StatisticsPage({admin}) {
  const [period, setPeriod] = useState('month');
  const [offset, setOffset] = useState(0);
  const [today, setToday] = useState(() => new Date());
  useEffect(() => {
    const timer = setInterval(() => setToday(new Date()), 60000);
    return () => clearInterval(timer);
  }, []);
  const range = calendar(period, offset, today);
  const path = admin ? '/admin/usage?from=' + range.from + '&until=' + range.until : '/me/usage';
  const {data, error, reload} = useQuery(path, 60000);
  const {totals, points} = aggregate(data ? (admin ? data.hours : data) : [], range);
  return <section className="view usage-view">
    <header className="admin-heading">
      <div><h1>Statistiques</h1><p className="intro">{admin ? 'Vue globale de tous les comptes' : 'Activité de mes appareils'}</p></div>
      <ButtonGroup className="providers" aria-label="Période">
        {Object.entries(periods).map(([id,label]) => <Button variant="ghost" key={id} className="provider"
          aria-pressed={period === id} onClick={() => {setPeriod(id);setOffset(0);}}>{label}</Button>)}
      </ButtonGroup>
    </header>
    <div className="usage-period">
      <Button disabled={!range.earlier} aria-label="Période précédente" onClick={() => setOffset(offset-1)}>‹</Button>
      <strong aria-live="polite">{range.label}</strong>
      <Button disabled={offset === 0} aria-label="Période suivante" onClick={() => setOffset(offset+1)}>›</Button>
    </div>
    {error && <p role="alert" className="error">{error} <Button onClick={reload}>Réessayer</Button></p>}
    {!data && !error && <p role="status">Chargement des statistiques…</p>}
    {data && <>
      <div className="usage-grid">
        <Traffic key={range.label} points={points} totals={totals} period={period}/>
        <Coverage totals={totals}/>
      </div>
      {admin && <div className="usage-grid admin-usage">
        <Providers totals={totals}/><Ranking users={data.top}/>
      </div>}
      <p className="muted">Mesures synchronisées par les applications CloudVPN. Actualisation chaque minute.</p>
    </>}
  </section>;
}
