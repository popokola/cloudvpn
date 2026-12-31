import {useEffect, useRef, useState} from 'react';
import {date, useMutation} from './pages';
import {api} from './state';
import {Button, Card, Feedback, Input} from './ui';

export function AttachPage({platform, defaultRate, sessions, onReady}) {
  const create = useMutation();
  const [enrollment, setEnrollment] = useState(null);
  const [copyStatus, setCopyStatus] = useState('');
  const command = useRef(null);
  const target = enrollment && sessions.data?.find(session => session.name === enrollment.name);
  const [expired, setExpired] = useState(false);
  useEffect(() => {
    if (!enrollment || target?.status === 'profile-ready') return;
    const timer = setTimeout(() => setExpired(true), Math.max(0, Date.parse(enrollment.expires) - Date.now()));
    return () => clearTimeout(timer);
  }, [enrollment, target?.status]);
  useEffect(() => {
    if (target?.shared?.ready) {
      onReady(target.name);
      location.hash = 'sessions';
    }
  }, [target, onReady]);

  function createCommand(event) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    create.run(async () => {
      const request = await api('/attachments', {method: 'POST', body: {
        label: form.get('label'), ip: form.get('ip'), port: Number(form.get('port')),
        public_slots: Number(form.get('public_slots')), rate_mbps: Number(form.get('rate_mbps'))
      }});
      setEnrollment(request);
      sessions.reload();
    });
  }

  async function copyCommand() {
    try {
      await navigator.clipboard.writeText(enrollment.command);
      setCopyStatus('Commande copiée.');
    } catch {
      command.current.focus();
      command.current.select();
      setCopyStatus('La commande est sélectionnée. Copie-la avec le clavier.');
    }
  }

  return <section className="view form-view">
    <h1>Rattacher un VPS existant</h1>
    <p className="intro">Ajoute un VPS Debian ou Ubuntu en mode VPN public. Prévois un accès SSH avec les droits root ou sudo et un port UDP accessible.</p>
    {platform && !platform.shared_vpn && <p className="hint">Le rattachement nécessite une API CloudVPN publique en HTTPS.</p>}
    <Card className="panel form-panel">
      {enrollment ? <div className="fields">
        <strong role="status">{target?.status === 'profile-ready' ? 'VPS rattaché · En attente de l’agent WireGuard…'
          : expired ? 'Commande expirée' : 'En attente du rattachement…'}</strong>
        <Feedback message={sessions.error} error/>
        {expired && !target && <Button onClick={() => {
          setEnrollment(null);
          setExpired(false);
          setCopyStatus('');
        }}>Recommencer</Button>}
        {!expired && target?.status !== 'profile-ready' && <>
          <p>Colle cette commande dans la session SSH du VPS. Elle est utilisable une seule fois et expire le {date.format(new Date(enrollment.expires))}.</p>
          <label htmlFor="attachment-command">Commande d’installation</label>
          <textarea id="attachment-command" className="field attachment-command" ref={command} readOnly rows={5}
            value={enrollment.command} spellCheck={false}/>
          <Button type="button" variant="primary" onClick={copyCommand}>Copier la commande</Button>
          {copyStatus && <p role="status">{copyStatus}</p>}
        </>}
        <a href="#sessions">Voir le rattachement dans VPN actifs</a>
      </div> : <form className="fields" onSubmit={createCommand}>
        <label>Nom du VPS<Input name="label" required maxLength={80}/></label>
        <label>Adresse IPv4 publique<Input name="ip" required inputMode="decimal" spellCheck={false}/></label>
        <label>Port UDP WireGuard<Input name="port" type="number" inputMode="numeric"
          min={1} max={65535} defaultValue={51821} required/></label>
        <label>Connexions simultanées maximum<Input name="public_slots" type="number" inputMode="numeric"
          min={1} max={100} defaultValue={10} required/></label>
        <label>Débit maximal par client (Mbit/s)<Input name="rate_mbps" type="number" inputMode="decimal"
          min={0.1} max={1000} step={0.1} defaultValue={defaultRate} required/></label>
        <Button type="submit" variant="primary" disabled={!platform?.shared_vpn || create.pending}>
          {create.pending ? 'Génération…' : 'Générer la commande SSH'}
        </Button>
        <Feedback {...create.notice}/>
      </form>}
    </Card>
  </section>;
}
