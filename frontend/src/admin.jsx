import {useEffect, useRef, useState} from 'react';
import {api, useQuery} from './state';
import {date, displayName, providerNames, useMutation} from './pages';
import {Badge, Button, Card, Feedback, Input, NativeSelect, Pagination, PaginationContent, PaginationItem, Table, TableBody, TableCell, TableHead, TableHeader, TableRow} from './ui';

const usersDefaults = {q: '', status: '', role: '', limit: 10, page: 0};
const historyDefaults = {q: '', category: '', provider: '', period: '', limit: 10, page: 0};

function useAdminList(path, accountID, defaults) {
  const key = 'cloudvpn:admin:' + accountID + ':' + path;
  const [filters, setFilters] = useState(() => {
    try {
      return {...defaults, ...JSON.parse(sessionStorage.getItem(key))};
    } catch {
      return defaults;
    }
  });
  const [search, setSearch] = useState(filters.q);

  useEffect(() => {
    try {
      sessionStorage.setItem(key, JSON.stringify(filters));
    } catch {
      // The list remains usable with storage disabled.
    }
  }, [filters, key]);

  useEffect(() => {
    const timer = setTimeout(() => setSearch(filters.q.trim()), 250);
    return () => clearTimeout(timer);
  }, [filters.q]);

  const query = new URLSearchParams();
  for (const [name, value] of Object.entries({...filters, q: search})) {
    if (value !== '') query.set(name, value);
  }
  const result = useQuery(path + '?' + query.toString());
  return {
    ...result,
    filters,
    update(patch) { setFilters(current => ({...current, page: 0, ...patch})); },
    reset() { setFilters(defaults); }
  };
}

function FilterSelect({label, value, options, onChange}) {
  return <label>{label}
    <NativeSelect value={value} onChange={event => onChange(event.target.value)}>
      {options.map(([key, text]) => <option value={key} key={key}>{text}</option>)}
    </NativeSelect>
  </label>;
}

function FilterSearch({list, placeholder}) {
  return <label className="admin-search">Rechercher
    <Input type="search" maxLength="200" value={list.filters.q} placeholder={placeholder}
      onChange={event => list.update({q: event.target.value})}/>
  </label>;
}

function FilterActions({list, defaults}) {
  const {page, limit, ...filters} = list.filters;
  const filtered = Object.entries(filters).some(([key, value]) => defaults[key] !== value);
  return <div className="filter-actions">
    <FilterSelect label="Par page" value={limit} onChange={value => list.update({limit: Number(value)})}
      options={[[10, '10'], [25, '25'], [50, '50']]}/>
    {filtered && <Button variant="ghost" onClick={list.reset}>Réinitialiser</Button>}
  </div>;
}

function ListPagination({list, singular, plural}) {
  const lastPage = useRef(null);
  useEffect(() => {
    if (list.data) lastPage.current = list.data;
  }, [list.data]);

  const page = list.data || (list.pending ? lastPage.current : null);
  if (!page) return null;
  const total = page.total + ' ' + (page.total === 1 ? singular : plural);
  const previousDisabled = page.page === 0 || list.pending;
  const nextDisabled = !page.has_more || list.pending;
  return <div className="list-pagination">
    <p className="muted" role="status">{total}
      {page.total_pages > 1 && <span className="sr-only"> · Page {page.page + 1} sur {page.total_pages}</span>}
    </p>
    {page.total_pages > 1 && <Pagination aria-label={'Pages · ' + plural}>
      <PaginationContent>
        <PaginationItem>
          <Button variant="ghost" aria-disabled={previousDisabled}
            onClick={() => { if (!previousDisabled) list.update({page: page.page - 1}); }}>
            <span className="page-arrow" aria-hidden="true">‹</span> Précédente
          </Button>
        </PaginationItem>
        <PaginationItem>
          <span className="page-current" aria-current="page" aria-label={'Page ' + (page.page + 1) + ' sur ' + page.total_pages}>
            {page.page + 1} / {page.total_pages}
          </span>
        </PaginationItem>
        <PaginationItem>
          <Button variant="ghost" aria-disabled={nextDisabled}
            onClick={() => { if (!nextDisabled) list.update({page: page.page + 1}); }}>
            Suivante <span className="page-arrow" aria-hidden="true">›</span>
          </Button>
        </PaginationItem>
      </PaginationContent>
    </Pagination>}
  </div>;
}

export function AccountsPage({account}) {
  const list = useAdminList('/admin/users', account.id, usersDefaults);
  const management = useMutation();
  const users = list.data?.users;

  function changeStatus(user) {
    management.run(async () => {
      await api('/admin/users/' + encodeURIComponent(user.id), {
        method: 'PATCH', body: {disabled: !user.disabled}
      });
      list.reload();
    }, user.disabled ? 'Compte activé.' : 'Compte désactivé et connexions révoquées.');
  }

  function remove(user) {
    if (!confirm('Supprimer définitivement le compte de ' + user.email + ' ?')) return;
    management.run(async () => {
      await api('/admin/users/' + encodeURIComponent(user.id), {method: 'DELETE'});
      list.reload();
    }, 'Compte supprimé.');
  }

  return <section className="view">
    <header className="admin-heading">
      <div>
        <h1>Utilisateurs</h1>
        <p className="intro">Gère les comptes autorisés à utiliser CloudVPN.</p>
      </div>
      <Button asChild variant="primary"><a href="#account-new">Ajouter un utilisateur</a></Button>
    </header>
    <Card className="panel list-panel" aria-label="Comptes">
      <div className="admin-filters">
        <FilterSearch list={list} placeholder="Nom ou e-mail"/>
        <FilterSelect label="Statut" value={list.filters.status} onChange={status => list.update({status})}
          options={[['', 'Tous les statuts'], ['active', 'Actifs'], ['disabled', 'Désactivés']]}/>
        <FilterSelect label="Rôle" value={list.filters.role} onChange={role => list.update({role})}
          options={[['', 'Tous les rôles'], ['admin', 'Administrateurs'], ['user', 'Utilisateurs']]}/>
        <FilterActions list={list} defaults={usersDefaults}/>
      </div>
      <Feedback message={list.error} error/>
      <Feedback {...management.notice}/>
      <div className="records" aria-busy={list.pending}>
        {list.pending && !users && <p className="muted" role="status">Chargement…</p>}
        {users?.length === 0 && <p className="muted">Aucun utilisateur pour ces filtres.</p>}
        {users?.map(user => <div className="record account-record" key={user.id}>
          <div className="account-summary">
            <div className="account-title">
              <strong>{displayName(user)}</strong>
              <Badge tone={user.disabled ? 'error' : 'ok'}>{user.disabled ? 'Désactivé' : 'Actif'}</Badge>
            </div>
            <p className="muted">{user.email} · {user.admin ? 'Administrateur' : 'Utilisateur'}</p>
          </div>
          {!user.admin && user.id !== account.id && <div className="account-actions">
            <Button disabled={management.pending} onClick={() => changeStatus(user)}
              aria-label={(user.disabled ? 'Activer ' : 'Désactiver ') + user.email}>
              {user.disabled ? 'Activer' : 'Désactiver'}
            </Button>
            <Button variant="danger" disabled={management.pending} onClick={() => remove(user)}
              aria-label={'Supprimer ' + user.email}>Supprimer</Button>
          </div>}
        </div>)}
      </div>
      <ListPagination list={list} singular="compte" plural="comptes"/>
    </Card>
  </section>;
}

export function NewAccountPage() {
  const add = useMutation();
  return <section className="view form-view">
    <h1>Ajouter un utilisateur</h1>
    <p className="intro"><a className="admin-back" href="#accounts">Retour aux utilisateurs</a></p>
    <Card className="panel form-panel">
      <form className="fields" onSubmit={event => {
        event.preventDefault();
        const form = event.currentTarget;
        const body = Object.fromEntries(new FormData(form));
        add.run(async () => {
          await api('/admin/users', {method: 'POST', body});
          form.reset();
        }, 'Compte créé.');
      }}>
        <div className="form-pair">
          <label>Prénom <Input name="first_name" maxLength="80"/></label>
          <label>Nom <Input name="last_name" maxLength="80"/></label>
        </div>
        <label>E-mail <Input name="email" type="email" required/></label>
        <label>Mot de passe initial <Input name="password" type="password" autoComplete="new-password" minLength="12" required/></label>
        <Button type="submit" variant="primary" disabled={add.pending}>{add.pending ? 'Création…' : 'Créer le compte'}</Button>
        <Feedback {...add.notice}/>
      </form>
    </Card>
  </section>;
}

const auditLabels = {
  'create-requested': 'Création demandée',
  'attach-requested': 'Rattachement demandé',
  attached: 'VPS rattaché',
  detached: 'VPS détaché',
  'create-rejected': 'Création refusée',
  created: 'VPS créé',
  deleted: 'VPS supprimé',
  recovered: 'VPS retrouvé chez le fournisseur',
  'verified-absent': 'Absence du VPS confirmée',
  'provision-error': 'Échec du provisionnement',
  'delete-error': 'Échec de la suppression',
  'account-created': 'Compte créé',
  'account-updated': 'Profil modifié',
  'account-enabled': 'Compte activé',
  'account-disabled': 'Compte désactivé',
  'account-deleted': 'Compte supprimé',
  login: 'Connexion au tableau de bord',
  logout: 'Déconnexion du tableau de bord'
};

export function HistoryPage({account}) {
  const list = useAdminList('/admin/history', account.id, historyDefaults);
  const events = list.data?.events;
  const scrollArea = useRef(null);
  useEffect(() => {
    if (events && scrollArea.current) scrollArea.current.scrollTop = 0;
  }, [events]);

  return <section className="view history-view">
    <h1>Historique</h1>
    <p className="intro">Connexions, comptes et opérations sur les VPS.</p>
    <Card className="panel history-panel" aria-label="Journal des événements">
      <div className="admin-filters">
        <FilterSearch list={list} placeholder="E-mail, destination ou nom du VPS"/>
        <FilterSelect label="Type" value={list.filters.category} onChange={category => list.update({category})}
          options={[['', 'Tous les événements'], ['vps', 'Opérations VPS'], ['access', 'Connexions'], ['accounts', 'Comptes'], ['errors', 'Erreurs VPS']]}/>
        <FilterSelect label="Fournisseur" value={list.filters.provider} onChange={provider => list.update({provider})}
          options={[['', 'Tous les fournisseurs'], ...Object.entries(providerNames)]}/>
        <FilterSelect label="Période" value={list.filters.period} onChange={period => list.update({period})}
          options={[['', 'Toute la période'], ['24h', '24 dernières heures'], ['7d', '7 derniers jours'], ['30d', '30 derniers jours']]}/>
        <FilterActions list={list} defaults={historyDefaults}/>
      </div>
      <Feedback message={list.error} error/>
      <div className="history-scroll" ref={scrollArea} role="region" aria-label="Résultats de l’historique"
        tabIndex={0} aria-busy={list.pending}>
        {list.pending && !events && <p className="muted history-message" role="status">Chargement…</p>}
        {events?.length === 0 && <p className="muted history-message">Aucun événement pour ces filtres.</p>}
        {events?.length > 0 && <Table className="history-table" aria-label="Événements">
          <TableHeader>
            <TableRow>
              <TableHead scope="col">Événement</TableHead>
              <TableHead scope="col">Date</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {events.map((event, index) => <TableRow key={event.at + ':' + index}>
              <TableCell>
                <strong>{[auditLabels[event.action] || event.action, event.destination].filter(Boolean).join(' · ')}</strong>
                <p className="muted">{[providerNames[event.provider], event.owner, event.name].filter(Boolean).join(' · ')}</p>
                {event.actor && event.actor !== event.owner && <p className="muted">Par {event.actor}</p>}
              </TableCell>
              <TableCell><time dateTime={event.at}>{date.format(new Date(event.at))}</time></TableCell>
            </TableRow>)}
          </TableBody>
        </Table>}
      </div>
      <ListPagination list={list} singular="événement" plural="événements"/>
    </Card>
  </section>;
}
