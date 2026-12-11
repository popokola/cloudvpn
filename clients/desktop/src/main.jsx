import {useCallback, useEffect, useState} from 'react';
import {createRoot} from 'react-dom/client';
import './style.css';

const client = window.cloudvpn;
const date = new Intl.DateTimeFormat('fr-FR', {dateStyle: 'medium', timeStyle: 'short'});
const statusLabels = {
  creating: 'Création en cours',
  'profile-ready': 'Disponible',
  'waiting-handshake': 'En attente',
  connected: 'VPN actif',
  deleting: 'Suppression en cours',
  'create-rejected': 'Création refusée',
  'cleanup-error': 'Suppression à confirmer',
  error: 'Erreur'
};
const tunnelLabels = {
  unavailable: 'Module VPN indisponible',
  disconnected: 'Déconnecté',
  connecting: 'Connexion en cours',
  connected: 'Tunnel actif',
  reasserting: 'Reconnexion en cours',
  disconnecting: 'Déconnexion en cours'
};

function Login({onLogin}) {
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

  return <main className="login">
    <form className="panel" onSubmit={submit}>
      <div className="brand"><span aria-hidden="true"/>CloudVPN</div>
      <h1>Connexion</h1>
      <label>E-mail<input autoComplete="username" type="email" name="email" required/></label>
      <label>Mot de passe<input autoComplete="current-password" type="password" name="password" required/></label>
      {error && <p className="error" role="alert">{error}</p>}
      <button className="primary" disabled={pending}>{pending ? 'Connexion…' : 'Se connecter'}</button>
    </form>
  </main>;
}

function Dashboard({account, onLogout}) {
  const [sessions, setSessions] = useState(null);
  const [tunnel, setTunnel] = useState(null);
  const [sessionsError, setSessionsError] = useState('');
  const [tunnelError, setTunnelError] = useState('');
  const [notice, setNotice] = useState('');
  const [pending, setPending] = useState(false);

  const refresh = useCallback(async () => {
    await Promise.all([
      client.sessions().then(data => {
        setSessions(data);
        setSessionsError('');
      }).catch(error => setSessionsError(error.message)),
      client.tunnel().then(data => {
        setTunnel(data);
        setTunnelError('');
      }).catch(error => setTunnelError(error.message))
    ]);
  }, []);

  useEffect(() => {
    let timer;
    let active = true;
    async function poll() {
      await refresh();
      if (active) timer = setTimeout(poll, 5000);
    }
    poll();
    return () => {
      active = false;
      clearTimeout(timer);
    };
  }, [refresh]);

  async function run(action) {
    setPending(true);
    setNotice('');
    try {
      await action();
    } catch (error) {
      setNotice(error.message);
    } finally {
      setPending(false);
    }
  }

  const active = ['connected', 'connecting', 'reasserting'].includes(tunnel?.status);
  const canConnect = tunnel?.available && tunnel.status === 'disconnected' && !tunnelError;
  const connectedSession = sessions?.find(session => session.name === tunnel?.name);

  return <>
    <header>
      <div className="brand"><span aria-hidden="true"/>CloudVPN</div>
      <div className="account">
        <span title={account.email}>{account.email}</span>
        <button disabled={pending} onClick={() => run(async () => {
          await client.logout();
          onLogout();
        })}>Se déconnecter</button>
      </div>
    </header>
    <main className="dashboard">
      <section className="panel tunnel">
        <div>
          <p className="muted">Connexion VPN</p>
          <h1>{tunnelError ? 'État indisponible' : tunnelLabels[tunnel?.status] || 'Vérification…'}</h1>
          {active && connectedSession && <p>{connectedSession.destination}</p>}
        </div>
        {active && <button disabled={pending} onClick={() => run(async () => setTunnel(await client.disconnect()))}>
          Déconnecter le VPN
        </button>}
      </section>
      {tunnelError && <p className="error" role="alert">{tunnelError}</p>}
      {tunnel && !tunnel.available && <p className="muted">Le module VPN signé est nécessaire pour connecter le tunnel depuis cette app.</p>}
      {notice && <p className="error" role="alert">{notice}</p>}
      <div className="section-title">
        <h2>Sessions actives</h2>
        <button disabled={pending} onClick={() => run(refresh)}>Actualiser</button>
      </div>
      {sessionsError && <p className="error" role="alert">{sessionsError}</p>}
      {!sessions && !sessionsError && <p className="muted" role="status">Chargement…</p>}
      {sessions?.length === 0 && <p className="panel muted">Crée un VPS dans le tableau de bord CloudVPN pour le retrouver ici.</p>}
      {sessions?.map(session => <article key={session.name} className="panel session">
        <div>
          <h3>{session.destination}</h3>
          <p className="muted">{session.provider === 'linode' ? 'Linode' : session.provider === 'hetzner' ? 'Hetzner' : 'Vultr'} · {statusLabels[session.status] || session.status}</p>
          <p className="muted">Expire le {date.format(new Date(session.expires))}</p>
        </div>
        {session.profile && <button className="primary"
          disabled={pending || !canConnect || session.busy}
          onClick={() => run(async () => setTunnel(await client.connect(session.name)))}>
          Connecter
        </button>}
      </article>)}
    </main>
  </>;
}

function App() {
  const [account, setAccount] = useState(null);
  return account
    ? <Dashboard account={account} onLogout={() => setAccount(null)}/>
    : <Login onLogin={setAccount}/>;
}

createRoot(document.getElementById('root')).render(<App/>);
