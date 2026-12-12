import {useEffect, useState} from 'react';
import {ArrowDownLeft, ArrowUpRight, ChevronLeft, ChevronRight, ShieldCheck, Clock3, ChartNoAxesColumn} from 'lucide-react';
import {Tabs, TabsList, TabsTrigger, TabsContent, Card, CardTitle, Progress} from './components/ui/statistics.jsx';
import {volume, duration, summarize} from './statistics.mjs';
import './statistics.css';

const periods = {day: 'Jour', month: 'Mois', year: 'Année'};
function TrafficChart({points, period}) {
  const [focus, setFocus] = useState(null);
  const max = Math.max(...points.map(p => p.sent + p.received));
  const step = period === 'day' ? 4 : period === 'month' ? 5 : 2;
  const point = points[focus];
  return <div className="traffic-chart">
    <div className="chart-detail" aria-live="polite">
      {point ? <>{point.label} · {volume(point.received)} reçus · {volume(point.sent)} envoyés</> :
        max > 0 ? 'Pic de trafic · ' + volume(max) : 'Aucun transfert VPN enregistré'}
    </div>
    <div className="chart-columns" onMouseLeave={() => setFocus(null)}>
      {points.map((p, i) => <button key={i} type="button" className="chart-column"
        aria-label={p.label + ' · ' + volume(p.received) + ' reçus · ' + volume(p.sent) + ' envoyés'}
        onMouseEnter={() => setFocus(i)} onFocus={() => setFocus(i)} onBlur={() => setFocus(null)}>
        <span className="bar-track">
          <span className="bar-sent" style={{height: (max ? p.sent / max * 100 : 0) + '%'}}/>
          <span className="bar-received" style={{height: (max ? p.received / max * 100 : 0) + '%'}}/>
        </span>
        <span className="axis-label">{i % step === 0 && (period !== 'month' || i + 2 < points.length) ? p.label : ''}</span>
      </button>)}
    </div>
  </div>;
}

function Summary({data, period, offset, navigate}) {
  const {total, points, title, earlier} = summarize(data.rows, period, offset);
  const ratio = total.observed ? total.protected / total.observed * 100 : null;
  const percent = ratio === null ? '—' : new Intl.NumberFormat('fr-FR', {maximumFractionDigits: 1}).format(ratio) + ' %';
  return <>
    <div className="period-nav">
      <button disabled={!earlier} onClick={() => navigate(offset - 1)} aria-label="Période précédente"><ChevronLeft size={16}/></button>
      <strong aria-live="polite">{title}</strong>
      <button disabled={!offset} onClick={() => navigate(offset + 1)} aria-label="Période suivante"><ChevronRight size={16}/></button>
    </div>
    <Card className="coverage">
      <div className="metric-header"><ShieldCheck size={19}/><CardTitle>Temps sous VPN</CardTitle></div>
      <div className="coverage-row">
        <strong className="metric-value">{total.observed ? duration(total.protected) : '—'}</strong>
        <strong className="percentage">{percent}</strong>
      </div>
      <Progress value={ratio} aria-label="Part du temps sous VPN"/>
      <p className="muted"><Clock3 size={14}/>{total.observed
        ? 'Sur ' + duration(total.observed) + ' de suivi, tous appareils cumulés.'
        : 'Aucune durée mesurée sur cette période.'}</p>
    </Card>
    <Card className="transfer-card">
      <div className="metric-header"><ChartNoAxesColumn size={18}/><CardTitle>Trafic VPN</CardTitle></div>
      <div className="transfer-row">
        <strong className="metric-value">{total.observed || total.received || total.sent ? volume(total.received + total.sent) : '—'}</strong>
        <div><ArrowDownLeft size={16}/>Reçu <strong>{volume(total.received)}</strong></div>
        <div><ArrowUpRight size={16}/>Envoyé <strong>{volume(total.sent)}</strong></div>
      </div>
      <TrafficChart key={title} points={points} period={period}/>
    </Card>
    <p className="stats-note muted">Le pourcentage indique la part du temps suivi pendant laquelle WireGuard a confirmé une connexion. Le suivi s’arrête à la fermeture de l’application et pendant la veille.</p>
    {!data.enabled && <p className="stats-note muted">Ce Mac affiche les statistiques synchronisées du compte. La mesure locale sera disponible avec le tunnel macOS.</p>}
    {data.warning && <p className="error" role="status">{data.warning}</p>}
  </>;
}

export default function Statistics() {
  const [period, setPeriod] = useState('month');
  const [offset, setOffset] = useState(0);
  const [data, setData] = useState(null);
  const [error, setError] = useState('');
  useEffect(() => {
    let cancelled = false, timer;
    async function refresh() {
      try {
        const next = await window.cloudvpn.usage();
        if (!cancelled) {setData(next); setError('');}
      } catch (e) {
        if (!cancelled) setError(e.message);
      }
      if (!cancelled) timer = setTimeout(refresh, 5000);
    }
    refresh();
    return () => {cancelled = true; clearTimeout(timer);};
  }, []);
  return <main className="workspace-main statistics">
    <Tabs value={period} onValueChange={value => {setPeriod(value); setOffset(0);}}>
      <header className="workspace-heading">
        <h1>Statistiques</h1>
        <TabsList aria-label="Période">
          {Object.entries(periods).map(([key, text]) => <TabsTrigger key={key} value={key}>{text}</TabsTrigger>)}
        </TabsList>
      </header>
      {error && <p className="error" role="alert">{error}</p>}
      {!data && !error && <p className="muted" role="status">Chargement des statistiques…</p>}
      {Object.keys(periods).map(key => <TabsContent key={key} value={key}>
        {data && period === key && <Summary data={data} period={key} offset={offset} navigate={setOffset}/>}
      </TabsContent>)}
    </Tabs>
  </main>;
}
