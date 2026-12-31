import {UpdateHint, UpdatePanel, useUpdates} from './Updates.jsx';
import {useCallback, useEffect, useRef, useState} from 'react';
import {createRoot} from 'react-dom/client';
import logo from '../../../frontend/public/cloudvpn-icon.png';
import './style.css';
import {ChartNoAxesCombined} from 'lucide-react';
import Statistics from './Statistics.jsx';

const client = window.cloudvpn;
const date = new Intl.DateTimeFormat('fr-FR', {dateStyle: 'medium', timeStyle: 'short'});
const providerNames = {vultr: 'Vultr', linode: 'Linode', hetzner: 'Hetzner', external: 'VPS rattaché'};

function Login({onLogin, notice, onRetrySession}) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');
  async function submit(event) {
    event.preventDefault();
    const form = event.currentTarget;
    const inputs = new FormData(form);
    setPending(true);
    setError('');
    try {
      onLogin(await client.login(inputs.get('email'), inputs.get('password')));
    } catch (error) {
      setError(error.message);
    } finally {
      form.elements.password.value = '';
      setPending(false);
    }
  }

  return <main className="centered login">
    <form onSubmit={submit}>
      <div className="login-heading">
        <img src={logo} alt="" width="56" height="56"/>
        <h1>Connexion à CloudVPN</h1>
      </div>
      <div className="credentials">
        <label htmlFor="email">Adresse e-mail</label>
        <input id="email" autoComplete="username" type="email" name="email" autoFocus required/>
        <label htmlFor="password">Mot de passe</label>
        <input id="password" autoComplete="current-password" type="password" name="password" required/>
      </div>
      {notice && <p className="login-notice muted" role="status">{notice}</p>}
      {onRetrySession && <button className="retry-session" type="button" disabled={pending} onClick={onRetrySession}>Réessayer la session</button>}
      {error && <p className="error" role="alert">{error}</p>}
      <div className="login-actions">
        <button className="primary" disabled={pending}>{pending ? 'Connexion…' : 'Se connecter'}</button>
      </div>
    </form>
  </main>;
}

function VPNChoices({sessions, selectedName, onSelect}) {
  return <fieldset className="vpn-list">
    <legend className="visually-hidden">Choisir un VPN</legend>
    {sessions.map(session => <label key={session.name} className="vpn">
      <span className="globe" aria-hidden="true"/>
      <span className="vpn-description">
        <strong>{session.destination}</strong>
        <span className="muted">{providerNames[session.provider] || session.provider} · {session.shared?.public ? 'VPN public' : session.shared ? 'VPN partagé' : 'VPN individuel'}</span>
        {session.shared && <span className="muted">{session.shared.used}/{session.shared.capacity} places occupées · {session.shared.rate_mbps} Mbit/s</span>}
      </span>
      <input type="radio" name="vpn" value={session.name}
        checked={selectedName === session.name} onChange={() => onSelect(session.name)}/>
    </label>)}
  </fieldset>;
}

function WindowsConnection({selected}) {
  const [state, setState] = useState({status: 'disconnected'});
  const [pending, setPending] = useState('');
  const [error, setError] = useState('');
  useEffect(() => {
    let cancelled = false;
    async function refresh() {
      try {
        const next = await client.tunnel();
        if (!cancelled) setState(next);
      } catch (e) {
        if (!cancelled) setError(e.message);
      }
    }
    refresh();
    const timer = setInterval(refresh, pending ? 200 : 1000);
    return () => { cancelled = true; clearInterval(timer); };
  }, [pending]);

  async function change(profile) {
    setPending(profile ? 'Vérification de l’accès…' : 'Déconnexion…');
    setError('');
    try {
      setState(await (profile ? client.connect(profile.name) : client.disconnect()));
    } catch (e) {
      setError(e.message);
    } finally {
      setPending('');
    }
  }

  const active = state.status === 'connected';
  const unknown = state.status === 'unknown';
  const changing = ['checking', 'downloading', 'connecting', 'disconnecting'].includes(state.status);
  const busy = pending || changing;
  const title = {connected: 'Connecté', disconnected: 'Tunnel inactif', unknown: 'État inconnu',
    checking: 'Vérification de l’accès…', downloading: 'Téléchargement du profil…',
    connecting: state.waiting ? 'En attente du serveur…' : 'Activation de WireGuard…',
    disconnecting: 'Déconnexion…'}[state.status];
  return <>
    <section className="connection-status" aria-label="État du tunnel">
      <div className="connection-icon"><img src={logo} alt="" width="42" height="42"/></div>
      <div aria-live="polite">
        <h2><span className="status-dot" style={active && !busy ? {background: '#20a464'} : undefined}/>{changing ? title : pending || title}</h2>
        <p className="muted">{state.status === 'connecting' ? 'Profil vérifié · ' + state.destination
          : state.destination || selected?.destination || 'Sélectionne un profil VPN.'}</p>
      </div>
      <div className="vpn-actions">
        {(active || unknown) && <button disabled={!!busy} onClick={() => change(null)}>Déconnecter</button>}
        {!unknown && (!active || (selected && selected.name !== state.name)) &&
          <button className="primary" disabled={!!busy || !selected} onClick={() => change(selected)}>
            {active ? 'Passer à ' + selected.destination : 'Connecter'}
          </button>}
      </div>
    </section>
    {(error || state.error) && <p className="error" role="alert">{error || state.error}</p>}
  </>;
}

function ConnectionStatus({selected}) {
  if (client.tunnel) return <WindowsConnection selected={selected}/>;
  return <section className="connection-status" aria-label="État du tunnel">
    <div className="connection-icon">
      <img src={logo} alt="" width="42" height="42"/>
    </div>
    <div>
      <h2><span className="status-dot" aria-hidden="true"/>Tunnel inactif</h2>
      <p className="muted">La connexion VPN est désactivée dans cette version.</p>
    </div>
    {selected && <div className="selected-profile" aria-live="polite">
      <span className="muted">Profil sélectionné</span>
      <strong>{selected.destination}</strong>
      {!selected.attached && <span className="muted">Expire le {date.format(new Date(selected.expires))}</span>}
    </div>}
  </section>;
}

function ProfileState({sessions, sessionsError, refreshing, onRefresh, onOpenDashboard}) {
  if (sessionsError) return <div className="profile-state" role="alert">
    <h3>Impossible de charger les VPN</h3>
    <p className="muted">{sessionsError}</p>
    <button disabled={refreshing} onClick={onRefresh}>Réessayer</button>
  </div>;
  if (sessions === null) return <div className="profile-state muted" role="status">
    Recherche des VPN disponibles…
  </div>;
  return <div className="profile-state">
    <span className="empty-profiles" aria-hidden="true"/>
    <div>
      <h3>Aucun VPN disponible</h3>
      <p className="muted">{onOpenDashboard
        ? 'Prépare un profil dans le tableau de bord. Il apparaîtra ici dès qu’il sera prêt.'
        : 'Les profils VPN de ton compte apparaîtront ici dès qu’ils seront prêts.'}</p>
    </div>
    {onOpenDashboard && <button className="dashboard-link" onClick={onOpenDashboard}>
      Ouvrir le tableau de bord <span aria-hidden="true">↗</span>
    </button>}
  </div>;
}

function Appearance() {
  const [theme, setTheme] = useState('');
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');
  useEffect(() => {
    client.getTheme().then(setTheme, error => setError(error.message));
  }, []);

  async function changeTheme(event) {
    if (pending) return;
    const choice = event.target.value;
    setPending(true);
    setError('');
    try {
      await client.setTheme(choice);
      setTheme(choice);
    } catch (error) {
      setError(error.message);
    } finally {
      setPending(false);
    }
  }

  return <section className="appearance">
    <strong id="appearance-title">Apparence</strong>
    <div className="theme-selector" role="radiogroup" aria-labelledby="appearance-title" aria-busy={pending}>
      {[['system', 'Système'], ['light', 'Claire'], ['dark', 'Sombre']].map(([value, label]) =>
        <label key={value}>
          <input className="visually-hidden" type="radio" name="theme" value={value}
            checked={theme === value} disabled={!theme} onChange={changeTheme}/>
          <span>{label}</span>
        </label>
      )}
    </div>
    {error && <p className="error" role="alert">{error}</p>}
  </section>;
}

function Dashboard({account, rememberError, onLogout, updates}) {
  const [view, setView] = useState('vpn');
  const [sessions, setSessions] = useState(null);
  const [sessionsError, setSessionsError] = useState('');
  const [logoutError, setLogoutError] = useState('');
  const [openError, setOpenError] = useState('');
  const [selectedName, setSelectedName] = useState('');
  const [refreshing, setRefreshing] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);
  const requestPending = useRef(false);

  const refresh = useCallback(async () => {
    if (requestPending.current) return;
    requestPending.current = true;
    setRefreshing(true);
    try {
      const {profiles, expired, changing} = await client.sessions();
      if (changing) return;
      if (expired) {
        onLogout('Ta session a expiré. Reconnecte-toi.');
        return;
      }
      const now = Date.now();
      const available = profiles.filter(session => {
        const shared = session.shared;
        const joinable = client.tunnel && shared?.ready && (shared.my_slot || shared.used < shared.capacity);
        return (session.profile || joinable) && !session.busy && Date.parse(session.expires) > now;
      });
      setSessions(available);
      setSelectedName(name => available.some(session => session.name === name) ? name : '');
      setSessionsError('');
    } catch (error) {
      setSessionsError(error.message);
    } finally {
      requestPending.current = false;
      setRefreshing(false);
    }
  }, [onLogout]);

  useEffect(() => {
    refresh();
    const timer = setInterval(refresh, 5000);
    return () => clearInterval(timer);
  }, [refresh]);

  async function logout() {
    setLoggingOut(true);
    setLogoutError('');
    try {
      await client.logout();
      onLogout();
    } catch (error) {
      setLogoutError(error.message);
      setLoggingOut(false);
    }
  }

  async function openDashboard() {
    setOpenError('');
    try {
      await client.openDashboard();
    } catch (error) {
      setOpenError(error.message);
    }
  }

  const selected = sessions?.find(session => session.name === selectedName);
  const keepProfiles = client.tunnel && sessions?.length > 0;
  const initial = account.email.charAt(0).toUpperCase();
  return <div className="workspace">
    <aside className="workspace-sidebar">
      <div className="workspace-brand"><img src={logo} alt="" width="24" height="24"/>CloudVPN</div>
      <nav aria-label="CloudVPN">
        <button aria-current={view === 'vpn' ? 'page' : undefined} onClick={() => setView('vpn')}>
          <span className="globe" aria-hidden="true"/>VPN
        </button>
        <button aria-current={view === 'statistics' ? 'page' : undefined} onClick={() => setView('statistics')}>
          <ChartNoAxesCombined size={18} aria-hidden="true"/>Statistiques
        </button>
        <button aria-current={view === 'account' ? 'page' : undefined} onClick={() => setView('account')}>
          <span className="account-initial" aria-hidden="true">{initial}</span>Compte
        </button>
      </nav>
      {view !== 'account' && <UpdateHint state={updates} onClick={() => setView('account')}/>}
    </aside>
    {view === 'vpn' ? <main className="workspace-main">
      <header className="workspace-heading">
        <h1>VPN</h1>
        <button className="refresh" disabled={refreshing} onClick={refresh}
          aria-label="Actualiser les profils VPN" title="Actualiser les profils VPN">
          <span aria-hidden="true">↻</span>
        </button>
      </header>
      <ConnectionStatus selected={sessionsError && !keepProfiles ? null : selected}/>
      {rememberError && <p className="error" role="status">{rememberError}</p>}
      <section className="profiles" aria-labelledby="profiles-heading">
        <h2 id="profiles-heading">Profils VPN</h2>
        {keepProfiles && sessionsError && <p className="error" role="status">
          {sessionsError} Dernière liste connue. Nouvelle tentative automatique.
        </p>}
        {(keepProfiles || !sessionsError) && sessions?.length > 0
          ? <VPNChoices sessions={sessions} selectedName={selectedName} onSelect={setSelectedName}/>
          : <ProfileState sessions={sessions} sessionsError={sessionsError} refreshing={refreshing}
            onRefresh={refresh} onOpenDashboard={account.admin === true ? openDashboard : undefined}/>}
        {openError && <p className="error" role="alert">{openError}</p>}
      </section>
    </main> : view === 'statistics' ? <Statistics/> : <main className="workspace-main">
      <header className="workspace-heading"><h1>Compte</h1></header>
      <section className="account-profile" aria-label="Compte CloudVPN">
        <span className="account-initial" aria-hidden="true">{initial}</span>
        <div><h2>Compte CloudVPN</h2><p className="muted">{account.email}</p></div>
      </section>
      <Appearance/>
      <UpdatePanel state={updates}/>
      <button className="logout" disabled={loggingOut} onClick={logout}>
        {loggingOut ? 'Déconnexion…' : 'Se déconnecter'}
      </button>
      {logoutError && <p className="error" role="alert">{logoutError}</p>}
    </main>}
  </div>;
}

function App() {
  const updates = useUpdates();
  const [showUpdates, setShowUpdates] = useState(false);
  const [account, setAccount] = useState(null);
  const [restoring, setRestoring] = useState(true);
  const [restoreError, setRestoreError] = useState(false);
  const [notice, setNotice] = useState('');
  const [rememberError, setRememberError] = useState('');
  const restore = useCallback(async () => {
    setRestoring(true);
    setRestoreError(false);
    try {
      setAccount(await client.restoreSession());
    } catch {
      setRestoreError(true);
    } finally {
      setRestoring(false);
    }
  }, []);
  useEffect(() => { restore(); }, [restore]);
  useEffect(() => {
    if (!restoring) client.layoutReady();
  }, [restoring]);

  const onLogout = useCallback((message = '') => {
    setAccount(null);
    setNotice(message);
    setRememberError('');
  }, []);
  return <>
    {client.integratedTitleBar && <div className={client.tunnel ? 'window-drag windows' : 'window-drag'} aria-hidden="true"/>}
    {restoring ? <main className="centered muted" role="status">Vérification de la session…</main>
      : account ? <Dashboard updates={updates} account={account} rememberError={rememberError} onLogout={onLogout}/>
      : showUpdates ? <main className="centered"><div>
        <UpdatePanel state={updates}/>
        <button className="logout" onClick={() => setShowUpdates(false)}>Retour à la connexion</button>
      </div></main>
      : <><Login notice={restoreError ? 'Impossible de restaurer la session enregistrée.' : notice}
        onRetrySession={restoreError ? restore : undefined}
        onLogin={({account, rememberError}) => {
          setAccount(account);
          setRememberError(rememberError);
          setRestoreError(false);
        }}/>
        <div className="login-update"><UpdateHint state={updates} onClick={() => setShowUpdates(true)}/></div></>}
  </>;
}

createRoot(document.getElementById('root')).render(<App/>);
