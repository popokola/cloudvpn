import {lazy, Suspense, useEffect, useLayoutEffect, useRef, useState} from 'react';
import {api, apiURL} from './state';
import {date, providerNames, useMutation} from './pages';
import {Badge, Button, ButtonGroup, Card, CountryFlag, Feedback, Input} from './ui';
import {vpnStatus} from './vpn-status';

const Cosmos = lazy(() => import('./cosmos'));

function ExpiryCountdown({expires}) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, []);
  const remaining = Math.ceil((Date.parse(expires) - now) / 1000);
  if (!Number.isFinite(remaining)) return null;
  if (remaining <= 0) return <p className="muted">Échéance de suppression atteinte</p>;
  const digits = [Math.floor(remaining / 3600), Math.floor(remaining / 60) % 60, remaining % 60]
    .map(value => String(value).padStart(2, '0')).join(':');
  return <p className="muted">Suppression prévue dans <time role="timer" dateTime={`PT${remaining}S`}>{digits}</time></p>;
}

function PublicLimits({shared, path, reload}) {
  const save = useMutation();
  const [editing, setEditing] = useState(false);
  if (!shared.limits_status) return null;
  if (shared.limits_status === 'upgrade') return <details>
    <summary>Mettre à jour l’agent pour modifier les limites</summary>
    <p>Exécute cette commande en SSH une fois sur ce VPS. L’agent CloudVPN redémarrera.</p>
    <textarea readOnly className="field attachment-command" aria-label="Mise à jour de l’agent" value={shared.upgrade_command}
      onFocus={event => event.target.select()}/>
    <Button onClick={() => save.run(() => navigator.clipboard.writeText(shared.upgrade_command), 'Commande copiée.')}>Copier la commande</Button>
    <Feedback {...save.notice}/>
  </details>;
  if (shared.limits_status === 'pending') return <p role="status">Application des limites sur le VPS…</p>;
  if (!editing) return <Button onClick={() => setEditing(true)}>Modifier les limites</Button>;
  return <form className="fields" onSubmit={event => {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    save.run(async () => {
      await api(path + '/limits', {method: 'PATCH', body: {
        public_slots: Number(data.get('capacity')), rate_mbps: Number(data.get('rate'))
      }});
      setEditing(false);
      reload();
    });
  }}>
    <label>Places simultanées<Input name="capacity" type="number" min="1" max="100" required defaultValue={shared.capacity}/></label>
    <label>Débit par client et par sens (Mbit/s)<Input name="rate" type="number" min="0.1" max="1000" step="0.1" required defaultValue={shared.rate_mbps}/></label>
    <small>La mise à jour peut interrompre brièvement le trafic du VPN public.</small>
    <Feedback {...save.notice}/>
    <div className="session-actions">
      <Button type="submit" variant="primary" disabled={save.pending}>Appliquer</Button>
      <Button disabled={save.pending} onClick={() => setEditing(false)}>Annuler</Button>
    </div>
  </form>;
}

function AttachmentAddress({session, reload}) {
  const update = useMutation();
  const [editing, setEditing] = useState(false);
  if (!editing) return <Button onClick={() => setEditing(true)}>Modifier l’adresse IP</Button>;
  return <form className="fields" onSubmit={event => {
    event.preventDefault();
    const ip = new FormData(event.currentTarget).get('ip');
    update.run(async () => {
      await api('/attachments/' + encodeURIComponent(session.name) + '/address', {
        method: 'PATCH', body: {ip}
      });
      setEditing(false);
      reload();
    });
  }}>
    <label>IPv4 publique du VPS<Input name="ip" defaultValue={session.ip} required autoFocus/></label>
    <p className="muted">Les clients CloudVPN utiliseront cette adresse à leur prochaine connexion. Les profils WireGuard importés devront être téléchargés à nouveau.</p>
    <Feedback {...update.notice}/>
    <div className="session-actions">
      <Button type="submit" variant="primary" disabled={update.pending}>Enregistrer l’adresse</Button>
      <Button type="button" disabled={update.pending} onClick={() => setEditing(false)}>Annuler</Button>
    </div>
  </form>;
}

function SessionCard({session, location, macImport, reload, admin}) {
  const opening = useMutation();
  const deletion = useMutation();
  const membership = useMutation();
  const diagnostic = useMutation();
  const [checkMessage, setCheckMessage] = useState('');
  const [assigning, setAssigning] = useState(false);
  const [detaching, setDetaching] = useState(false);
  const copyCleanup = useMutation();
  const addClientButton = useRef(null);
  const clientEmail = useRef(null);
  const assignmentID = 'assign-' + session.name;

  function cancelAssignment() {
    setAssigning(false);
    addClientButton.current?.focus();
  }
  const [notice, setNotice] = useState('');
  const [downloaded, setDownloaded] = useState(false);
  const [qr, setQR] = useState(false);
  const access = useMutation();
  const [qrError, setQRError] = useState(false);
  const path = '/sessions/' + encodeURIComponent(session.name);
  const shared = session.shared;
  const [label, tone] = vpnStatus(session);
  const hasSpace = shared?.ready && shared.used < shared.capacity;
  const canCheck = admin && shared?.can_check && !shared.ready;
  const startupHint = {
    'waiting-ip': 'CloudVPN vérifie régulièrement si le fournisseur a attribué une adresse IP.',
    'waiting-agent': 'Le VPS a une adresse IP. CloudVPN attend le premier contact de l’agent WireGuard.',
    'agent-timeout': 'Le VPS a une adresse IP, mais l’agent n’a pas contacté l’API. Consulte les journaux de démarrage du VPS.',
    'agent-offline': 'L’agent WireGuard ne répond plus. Les vérifications continuent automatiquement.'
  }[shared?.phase];

  function checkServer() {
    setCheckMessage('');
    diagnostic.run(async () => {
      const current = await api(path + '/diagnostic');
      setCheckMessage(current.agent_ready ? 'Le VPS et son agent sont prêts.'
        : current.provider_ip_available ? 'Le fournisseur confirme l’adresse IP. L’agent WireGuard ne répond pas encore.'
          : 'Le fournisseur n’a pas encore attribué d’adresse IP.');
      reload();
    });
  }

  function join(email) {
    membership.run(async () => {
      await api(path + '/join', {method: 'POST', body: email ? {email} : {}});
      setAssigning(false);
      reload();
    }, email ? 'Place attribuée.' : 'Place réservée. Ton profil est en cours de synchronisation.');
  }

  function leave(slot, ref, message) {
    if (!confirm(message)) return;
    membership.run(async () => {
      await api(path + '/peers/' + slot, {method: 'DELETE', body: {ref}});
      reload();
    }, 'Place libérée.');
  }
  const rejected = session.status === 'create-rejected';
  const awaitingEnrollment = session.status === 'awaiting-enrollment';
  const details = [!session.attached && session.owner, session.ip,
    session.created_at && (session.attached ? 'Ajouté le ' : 'Créé le ') + date.format(new Date(session.created_at)),
    (!session.attached || awaitingEnrollment) && (awaitingEnrollment ? 'Commande valable jusqu’au ' : 'Expire le ') +
      date.format(new Date(session.expires))].filter(Boolean);
  if (session.ping_ms) details.push(session.ping_ms.toFixed(1) + ' ms mesurées');

  const cleanupCommand = session.attached && !awaitingEnrollment && /^cvpn-[a-z0-9-]+$/.test(session.name)
    ? `(set -e; f=$(mktemp); trap 'rm -f -- "$f"' EXIT; curl -fsS --proto '=https' '${new URL(apiURL('/attachments/installer'), window.location.href).href.replaceAll("'", "%27")}' -o "$f"; if [ "$(id -u)" -eq 0 ]; then bash "$f" --uninstall ${session.name}; else sudo bash "$f" --uninstall ${session.name}; fi)`
    : '';
  return <Card className={`panel session-card${shared?.public ? ' session-card--public' : ''}`} id={'vpn-' + session.name} tabIndex={-1}>
    <div className="session-head">
      <h2 className="session-destination">
        <CountryFlag country={location?.Country}/>
        {session.destination} · {session.attached ? 'VPS rattaché' : providerNames[session.provider]}
      </h2>
      <div className="session-badges">
        {admin && !shared && <Badge>VPN individuel</Badge>}
        {shared?.public && <Badge>VPN public</Badge>}
        <Badge tone={tone}>{label}</Badge>
      </div>
    </div>
    <p className="muted">{details.join(' · ')}</p>
    {!session.attached && !rejected && !['deleting', 'cleanup-error'].includes(session.status) &&
      <ExpiryCountdown expires={session.expires}/>}
    {shared && <div className="shared-details">
      <strong>{shared.used}/{shared.capacity} places occupées</strong>
      <span className="muted">{shared.rate_mbps.toLocaleString('fr')} Mbit/s max. par client</span>
      {shared.public && shared.ready && !hasSpace && !shared.my_slot && <span className="muted">Serveur complet</span>}
    </div>}
    {admin && shared?.peers?.length > 0 && <ul className="shared-peers" aria-label="Clients de ce VPN">
      {shared.peers.map(peer => <li key={peer.ref}>
        <span>Place {peer.slot} · {peer.email}</span>
        <Button variant="ghost" disabled={membership.pending || session.busy}
          aria-label={'Libérer la place de ' + peer.email}
          onClick={() => leave(peer.slot, peer.ref, 'Retirer ' + peer.email + ' de ce VPN et désactiver son profil ?')}>Libérer</Button>
      </li>)}
    </ul>}
    <Feedback message={session.error} error/>
    {canCheck && <p className="hint">{startupHint}</p>}
    {canCheck && <Feedback message={checkMessage}/>}
    {canCheck && <Feedback {...diagnostic.notice}/>}
    {admin && session.attached && session.status === 'profile-ready' && !shared?.ready &&
      <p className="hint">Vérifie le service cloudvpn-attached-agent sur le VPS et son accès HTTPS à CloudVPN.</p>}
    <div className="session-actions">
      {canCheck && <Button disabled={diagnostic.pending} onClick={checkServer}>
        {diagnostic.pending ? 'Vérification…' : 'Vérifier le serveur'}
      </Button>}
      {shared && !shared.my_slot && hasSpace && <Button variant="primary" disabled={membership.pending}
        onClick={() => join()}>{membership.pending ? 'Demande en cours…' : shared.public ? 'Rejoindre le VPN' : 'Créer mon profil'}</Button>}
      {admin && shared && !shared.public && <Button ref={addClientButton} aria-expanded={assigning && hasSpace}
        aria-controls={assigning && hasSpace ? assignmentID : undefined} disabled={!hasSpace || membership.pending}
        onClick={() => {
          if (assigning) clientEmail.current?.focus();
          else setAssigning(true);
        }}>Ajouter un client</Button>}
      {shared?.my_slot && (!admin || shared.public) && <Button variant="danger" disabled={membership.pending || session.busy}
        onClick={() => leave(shared.my_slot, shared.my_ref, 'Libérer ta place et désactiver ton profil VPN ?')}>
        {shared.public ? 'Se déconnecter et libérer la place' : 'Libérer ma place'}
      </Button>}
      {session.profile && <>
        <Button variant="primary" disabled={access.pending} onClick={() => access.run(async () => {
          await api('/me');
          const link = document.createElement('a');
          link.href = apiURL(path + '/config');
          link.download = session.profile;
          link.click();
          setDownloaded(true);
          setNotice(macImport
            ? 'Une fois le profil téléchargé, clique sur « Importer dans WireGuard ».'
            : 'Ouvre WireGuard, choisis l’import depuis un fichier et sélectionne le profil .conf téléchargé.');
        })}>Télécharger le profil</Button>
        {macImport && <Button disabled={!downloaded || session.busy || opening.pending} onClick={() => opening.run(async () => {
          const result = await api(path + '/open-mac', {method: 'POST'});
          setNotice(result.prepared
            ? 'Confirme l’import dans WireGuard, puis active le tunnel.'
            : 'Dans WireGuard, utilise ⌘O et sélectionne le profil téléchargé.');
        })}>{opening.pending ? 'Ouverture…' : 'Importer dans WireGuard'}</Button>}
        <Button aria-expanded={qr} disabled={access.pending} onClick={() => access.run(async () => {
          if (!qr) await api('/me');
          setQRError(false);
          setQR(value => !value);
        })}>{qr ? 'Masquer le QR privé' : 'Afficher le QR privé'}</Button>
      </>}
      {admin && shared?.public && <PublicLimits shared={shared} path={path} reload={reload}/>}
      {admin && session.attached && !session.busy && !['deleting', 'cleanup-error'].includes(session.status) &&
        <AttachmentAddress session={session} reload={reload}/>}
      {(!shared || admin) && <Button variant={rejected ? 'outline' : 'danger'}
        disabled={session.busy || session.status === 'deleting' || deletion.pending}
        onClick={() => {
          if (cleanupCommand) { setDetaching(value => !value); return; }
          const message = session.attached ? 'Retirer ce VPS du dashboard et révoquer ses profils CloudVPN ?'
            : shared ? 'Supprimer ce VPS et désactiver tous ses profils VPN ?' : 'Supprimer ce VPS et désactiver son profil VPN ?';
          if (!rejected && !confirm(message)) return;
          deletion.run(async () => {
            await api(path, {method: 'DELETE'});
            reload();
          });
        }}>{rejected ? 'Fermer' : session.attached ? 'Détacher le VPS' : 'Supprimer le VPS'}</Button>}
    </div>
    {detaching && <div className="fields session-cleanup">
      <p>Exécute cette commande en SSH sur ce VPS pour retirer l’agent, l’interface et le pare-feu CloudVPN. Confirme ensuite pour retirer le VPS de la liste et révoquer ses profils.</p>
      <textarea className="field attachment-command" aria-label="Commande de nettoyage CloudVPN" readOnly rows={3}
        value={cleanupCommand} onFocus={event => event.target.select()}/>
      <div className="session-actions">
        <Button onClick={() => copyCleanup.run(() => navigator.clipboard.writeText(cleanupCommand), 'Commande copiée.')}>Copier la commande SSH</Button>
        <Button variant="danger" disabled={deletion.pending} onClick={() => deletion.run(async () => {
          await api(path, {method: 'DELETE'});
          reload();
        })}>Confirmer le détachement</Button>
        <Button onClick={() => setDetaching(false)}>Annuler</Button>
      </div>
      <Feedback {...copyCleanup.notice}/>
    </div>}
    {assigning && hasSpace && <form className="fields shared-assignment" id={assignmentID}
      aria-labelledby={assignmentID + '-title'} onKeyDown={event => {
        if (event.key === 'Escape' && !membership.pending) {
          event.preventDefault();
          cancelAssignment();
        }
      }} onSubmit={event => {
        event.preventDefault();
        if (!membership.pending) join(String(new FormData(event.currentTarget).get('email')).trim());
      }}>
      <h3 id={assignmentID + '-title'}>Attribuer une place</h3>
      <label>E-mail du client
        <Input ref={clientEmail} autoFocus name="email" type="email" maxLength="254" required/>
      </label>
      <div className="shared-assignment-actions">
        <Button type="submit" variant="primary" disabled={membership.pending}>
          {membership.pending ? 'Attribution…' : 'Attribuer le profil'}
        </Button>
        <Button onClick={cancelAssignment} disabled={membership.pending}>Annuler</Button>
      </div>
      <a className="admin-back" href="#account-new">Créer un compte client</a>
    </form>}
    {shared?.my_slot && !session.profile && <p className="hint" role="status">
      {shared.ready ? 'Ton profil est en cours de synchronisation.' : 'Ton profil sera disponible quand le serveur sera prêt.'}
    </p>}
    {shared?.public && shared.my_slot > 0 && <p className="hint">
      Active le profil dans WireGuard. Sans signe de connexion WireGuard pendant environ 3 minutes, la place est libérée et le profil expire.
    </p>}
    <Feedback {...membership.notice}/>
    <Feedback message={notice}/>
    <Feedback {...access.notice}/>
    <Feedback {...opening.notice}/>
    <Feedback {...deletion.notice}/>
    {session.profile && qr && <Card className="session-qr" aria-label="QR WireGuard privé">
      {qrError
        ? <Feedback message="Le QR est indisponible." error/>
        : <><img src={apiURL(path + '/qr')} crossOrigin="use-credentials" alt="QR WireGuard privé" onError={() => setQRError(true)}/>
          <div>
            <h3>Importer le profil sur ton téléphone</h3>
            <p className="muted">Scanne ce code depuis l’application WireGuard.</p>
            <p className="hint">Ce QR contient une clé privée.</p>
          </div></>}
    </Card>}
  </Card>;
}

function ClientSettings({defaultRate, saveDefaultRate, sharedAvailable, hasShared}) {
  const update = useMutation();

  return <Card className="panel client-settings" aria-labelledby="client-settings-title">
    <div>
      <h2 id="client-settings-title">Clients VPN</h2>
      <p className="muted">{hasShared
        ? 'Ajoute des clients sur les VPS partagés dans la liste ci-dessous.'
        : 'Les VPN individuels ont un seul profil. Crée un VPS partagé pour attribuer jusqu’à cinq profils.'}</p>
      {sharedAvailable
        ? <Button asChild className="client-settings-link"><a href="#create">Créer un VPS partagé</a></Button>
        : <p className="hint">La création d’un VPS partagé nécessite une API CloudVPN publique en HTTPS.</p>}
    </div>
    <form className="client-default" onSubmit={event => {
      event.preventDefault();
      const rate = Number(new FormData(event.currentTarget).get('rate'));
      update.run(() => saveDefaultRate(rate), 'Débit par défaut enregistré.');
    }}>
      <label>Débit par client et par sens (Mbit/s)
        <Input type="number" name="rate" min="1" max="100" step="1" required defaultValue={defaultRate}/>
      </label>
      <Button type="submit" disabled={update.pending}>{update.pending ? 'Enregistrement…' : 'Enregistrer'}</Button>
      <p className="muted">Pour les nouveaux VPS partagés.</p>
      <Feedback {...update.notice}/>
    </form>
  </Card>;
}

export function SessionsPage({account, sessions, platform, defaultRate, saveDefaultRate, locations = [], initialDetail, clearDetail}) {
  const [mode, setMode] = useState('list');
  const [detail, setDetail] = useState(initialDetail);
  useEffect(() => { if (initialDetail) clearDetail(null); }, [initialDetail, clearDetail]);
  useLayoutEffect(() => {
    if (mode !== 'list' || !detail) return;
    const target = document.getElementById('vpn-' + detail);
    target?.focus({preventScroll: true});
    target?.scrollIntoView({block: 'center'});
  }, [mode, detail]);
  const entries = sessions.data || [];
  const available = account.admin ? [] : entries.filter(session => session.shared && !session.shared.my_slot);
  const profiles = account.admin ? entries : entries.filter(session => !session.shared || session.shared.my_slot);
  const renderCard = session => <SessionCard key={session.name} session={session} admin={account.admin}
    location={locations.find(item => item.Provider === session.provider && item.Name === session.destination)}
    macImport={platform?.mac_import} reload={sessions.reload}/>;

  return <section className={mode === 'cosmos' ? 'view vpn-view--cosmos' : 'view'}>
    <div className="vpn-view-heading">
      <h1>VPN actifs</h1>
      <ButtonGroup className="vpn-view-switch" aria-label="Affichage des VPN">
        <Button variant="ghost" aria-pressed={mode === 'list'} onClick={() => { setDetail(null); setMode('list'); }}>Liste</Button>
        <Button variant="ghost" aria-pressed={mode === 'cosmos'} onClick={() => setMode('cosmos')}>Cosmos</Button>
      </ButtonGroup>
    </div>
    {mode === 'list' && <p className="intro">{account.admin ? 'Gère les VPS et leurs places.' : 'Choisis un serveur disponible pour créer ton profil WireGuard.'}</p>}
    <Feedback message={sessions.error} error/>
    {sessions.pending && !sessions.data && <p className="muted" role="status">Chargement…</p>}
    {mode === 'list' && account.admin && <ClientSettings defaultRate={defaultRate} saveDefaultRate={saveDefaultRate}
      sharedAvailable={platform?.shared_vpn} hasShared={entries.some(session => session.shared)}/>}
    {sessions.data && (mode === 'cosmos'
      ? <Suspense fallback={<p className="muted" role="status">Chargement du globe…</p>}>
        <Cosmos sessions={entries} locations={locations} onDetails={name => {
          setDetail(name);
          setMode('list');
        }}/>
      </Suspense>
      : account.admin ? <div className="session-list">
      {profiles.length ? profiles.map(renderCard) : <Card className="panel muted">Aucun VPS en cours.</Card>}
    </div> : <>
      {profiles.length > 0 && <section className="session-group" aria-labelledby="my-vpn-profiles">
        <h2 id="my-vpn-profiles">Mes profils</h2>
        <div className="session-list">{profiles.map(renderCard)}</div>
      </section>}
      <section className="session-group" aria-labelledby="available-vpn">
        <h2 id="available-vpn">Serveurs disponibles</h2>
        <div className="session-list">
          {available.length ? available.map(renderCard) : <Card className="panel muted">Aucun serveur avec une place libre.</Card>}
        </div>
      </section>
    </>)}
    {mode === 'list' && <footer className="foot">
      <a href="https://apps.apple.com/app/wireguard/id1441195209" target="_blank" rel="noopener noreferrer">WireGuard pour Apple</a>
      <a href="https://play.google.com/store/apps/details?id=com.wireguard.android" target="_blank" rel="noopener noreferrer">WireGuard pour Android</a>
    </footer>}
  </section>;
}
