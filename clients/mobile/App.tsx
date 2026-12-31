import {StatusBar} from 'expo-status-bar';
import {useEffect, useMemo, useState, type ReactNode} from 'react';
import {
  ActivityIndicator,
  KeyboardAvoidingView,
  Linking,
  Platform,
  Pressable,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  useColorScheme,
  View,
} from 'react-native';
import {SafeAreaProvider, SafeAreaView} from 'react-native-safe-area-context';
import {api, APIError, type Account, type VpnSession} from './src/api';

const light = {
  background: '#F6F7F9', card: '#FFFFFF', text: '#1C2431', muted: '#4C5A6D',
  border: '#DCE1E9', accent: '#264A93', buttonText: '#FFFFFF', error: '#9F2439',
  badge: '#EBF1FC',
};
const dark = {
  background: '#161A22', card: '#202632', text: '#EDF2FA', muted: '#B3C0D3',
  border: '#3A4455', accent: '#ACC5FF', buttonText: '#16264A', error: '#FF9CAC',
  badge: '#2C3850',
};
type Theme = typeof light;
type Styles = ReturnType<typeof makeStyles>;

const labels: Record<string, string> = {
  creating: 'Création en cours',
  'profile-ready': 'Profil disponible',
  'waiting-handshake': 'En attente',
  connected: 'VPN actif',
  deleting: 'Suppression en cours',
  'create-rejected': 'Création refusée',
  'cleanup-error': 'Suppression à confirmer',
  error: 'Erreur',
};
const date = new Intl.DateTimeFormat('fr-FR', {dateStyle: 'medium', timeStyle: 'short'});

function message(error: unknown) {
  return error instanceof Error ? error.message : 'La requête a échoué.';
}

function Action({children, onPress, disabled, primary, styles}: {
  children: ReactNode;
  onPress: () => void;
  disabled?: boolean;
  primary?: boolean;
  styles: Styles;
}) {
  return <Pressable
    accessibilityRole="button"
    accessibilityState={{disabled: Boolean(disabled)}}
    disabled={disabled}
    onPress={onPress}
    style={({pressed}) => [styles.button, primary && styles.primary, (pressed || disabled) && styles.dimmed]}>
    <Text style={primary ? styles.primaryLabel : styles.buttonLabel}>{children}</Text>
  </Pressable>;
}

function Login({styles, theme, onLogin}: {
  styles: Styles;
  theme: Theme;
  onLogin: (account: Account) => void;
}) {
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');

  async function submit() {
    if (pending || !email.trim() || !password) return;
    setError('');
    setPending(true);
    try {
      onLogin(await api.login(email, password));
    } catch (error) {
      setError(message(error));
    } finally {
      setPassword('');
      setPending(false);
    }
  }

  return <KeyboardAvoidingView style={styles.fill} behavior={Platform.OS === 'ios' ? 'padding' : undefined}>
    <ScrollView contentContainerStyle={styles.centered} keyboardShouldPersistTaps="handled">
      <View style={styles.loginCard}>
        <Text style={styles.brand}>CloudVPN</Text>
        <Text accessibilityRole="header" style={styles.title}>Connexion</Text>
        <Text style={styles.label}>E-mail</Text>
        <TextInput
          accessibilityLabel="E-mail" style={styles.field} autoCapitalize="none" autoCorrect={false}
          keyboardType="email-address" autoComplete="email" placeholder="nom@exemple.fr"
          placeholderTextColor={theme.muted} value={email} onChangeText={setEmail} editable={!pending}
        />
        <Text style={styles.label}>Mot de passe</Text>
        <TextInput
          accessibilityLabel="Mot de passe" style={styles.field} autoComplete="current-password"
          secureTextEntry value={password} onChangeText={setPassword} editable={!pending}
          returnKeyType="go" onSubmitEditing={submit}
        />
        {error ? <Text accessibilityRole="alert" style={styles.error}>{error}</Text> : null}
        <Action primary styles={styles} onPress={submit} disabled={pending || !email.trim() || !password}>
          {pending ? 'Connexion…' : 'Se connecter'}
        </Action>
      </View>
    </ScrollView>
  </KeyboardAvoidingView>;
}

function Sessions({account, sessions, error, refreshing, onRefresh, onMembership, onLogout, loggingOut, theme, styles}: {
  account: Account;
  sessions: VpnSession[] | null;
  error: string;
  refreshing: boolean;
  onRefresh: () => void;
  onMembership: (session: VpnSession) => void;
  onLogout: () => void;
  loggingOut: boolean;
  theme: Theme;
  styles: Styles;
}) {
  const name = [account.first_name, account.last_name].filter(Boolean).join(' ');
  return <ScrollView
    contentContainerStyle={styles.dashboard}
    refreshControl={<RefreshControl refreshing={refreshing} onRefresh={onRefresh} tintColor={theme.accent}/>}>
    <Text style={styles.brand}>CloudVPN</Text>
    <View style={styles.accountRow}>
      <View style={styles.accountDetails}>
        {name ? <Text style={styles.label}>{name}</Text> : null}
        <Text style={styles.muted}>{account.email}</Text>
      </View>
      <Action styles={styles} onPress={onLogout} disabled={loggingOut || refreshing}>
        {loggingOut ? 'Déconnexion…' : 'Se déconnecter'}
      </Action>
    </View>
    <Text accessibilityRole="header" style={styles.title}>Sessions actives</Text>
    {error ? <Text accessibilityRole="alert" style={styles.error}>{error}</Text> : null}
    {!sessions && !error ? <ActivityIndicator color={theme.accent}/> : null}
    {sessions?.length === 0 ? <View style={styles.card}>
      <Text style={styles.muted}>Crée un VPS dans le tableau de bord web pour le retrouver ici.</Text>
    </View> : null}
    {sessions?.map(session => <View key={session.name} style={styles.card}>
      <View style={styles.sessionHeading}>
        <Text style={styles.sessionTitle}>{session.destination}</Text>
        <Text style={styles.badge}>{session.shared
          ? session.shared.public ? 'VPN public' : 'VPN partagé'
          : labels[session.status] ?? session.status}</Text>
      </View>
      <Text style={styles.muted}>{session.attached ? 'VPS rattaché' : session.provider === 'linode' ? 'Linode' : session.provider === 'hetzner' ? 'Hetzner' : 'Vultr'}</Text>
      {!session.attached && <Text style={styles.muted}>Expire le {date.format(new Date(session.expires))}</Text>}
      {session.shared && <>
        <Text style={styles.muted}>{session.shared.used}/{session.shared.capacity} places occupées · {session.shared.rate_mbps} Mbit/s</Text>
        {!session.shared.ready ? <Text style={styles.muted}>Serveur indisponible</Text>
          : session.shared.my_slot ? <Text style={styles.muted}>{session.profile ? 'Profil disponible' : 'Synchronisation du profil…'}</Text>
          : session.shared.used >= session.shared.capacity ? <Text style={styles.muted}>Serveur complet</Text> : null}
        {session.profile && <Action styles={styles} onPress={() => Linking.openURL('https://cloudvpn.c6x.dev/#sessions')}>
          Ouvrir le tableau de bord pour importer le profil
        </Action>}
        {Boolean(session.shared.my_slot || (session.shared.ready && session.shared.used < session.shared.capacity)) &&
          <Action styles={styles} disabled={refreshing || loggingOut} onPress={() => onMembership(session)}>
            {session.shared.my_slot ? 'Libérer ma place' : 'Rejoindre le VPN'}
          </Action>}
      </>}
    </View>)}
    {sessions?.some(session => session.profile) ? <Text style={styles.muted}>
      La connexion au tunnel sera disponible dans une version avec le module VPN natif.
    </Text> : null}
  </ScrollView>;
}

function CloudVPN() {
  const isDark = useColorScheme() === 'dark';
  const theme = isDark ? dark : light;
  const styles = useMemo(() => makeStyles(theme), [theme]);
  const [account, setAccount] = useState<Account | null | undefined>(undefined);
  const [sessions, setSessions] = useState<VpnSession[] | null>(null);
  const [refreshing, setRefreshing] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);
  const [error, setError] = useState('');
  const [restoreVersion, setRestoreVersion] = useState(0);

  useEffect(() => {
    let active = true;
    api.me().then(
      result => { if (active) setAccount(result); },
      error => {
        if (!active) return;
        if (error instanceof APIError && error.status === 401) setAccount(null);
        else setError(message(error));
      },
    );
    return () => { active = false; };
  }, [restoreVersion]);

  useEffect(() => {
    if (!account) return;
    let active = true;
    api.sessions().then(
      result => { if (active) setSessions(result); },
      error => {
        if (!active) return;
        if (error instanceof APIError && error.status === 401) setAccount(null);
        else setError(message(error));
      },
    );
    return () => { active = false; };
  }, [account]);

  async function refresh(membership?: VpnSession) {
    if (refreshing || loggingOut || (!sessions && !error)) return;
    setRefreshing(true);
    setError('');
    try {
      if (membership) await api.membership(membership);
      setSessions(await api.sessions());
    } catch (error) {
      if (error instanceof APIError && error.status === 401) {
        setSessions(null);
        setAccount(null);
      } else {
        setError(message(error));
      }
    } finally {
      setRefreshing(false);
    }
  }

  useEffect(() => {
    if (!account || !sessions || refreshing || loggingOut || error) return;
    const timer = setTimeout(() => refresh(), sessions.some(s => s.shared?.my_slot && !s.profile) ? 3000 : 15000);
    return () => clearTimeout(timer);
  }, [account, sessions, refreshing, loggingOut, error]);

  async function logout() {
    if (loggingOut || refreshing) return;
    setLoggingOut(true);
    setError('');
    try {
      await api.logout();
      setSessions(null);
      setAccount(null);
    } catch (error) {
      if (error instanceof APIError && error.status === 401) {
        setSessions(null);
        setAccount(null);
      } else {
        setError(message(error));
      }
    } finally {
      setLoggingOut(false);
    }
  }

  return <SafeAreaView style={styles.screen}>
    <StatusBar style={isDark ? 'light' : 'dark'}/>
    {account === undefined ? <View style={styles.centered}>
      {error ? <>
        <Text accessibilityRole="alert" style={styles.error}>{error}</Text>
        <Action styles={styles} onPress={() => {
          setError('');
          setRestoreVersion(value => value + 1);
        }}>Réessayer</Action>
      </> : <ActivityIndicator accessibilityLabel="Connexion à CloudVPN" color={theme.accent}/>}
    </View> : account === null ? <Login theme={theme} styles={styles} onLogin={result => {
      setError('');
      setSessions(null);
      setAccount(result);
    }}/> : <Sessions
      account={account} sessions={sessions} error={error} refreshing={refreshing} onRefresh={() => refresh()} onMembership={refresh}
      theme={theme} styles={styles} onLogout={logout} loggingOut={loggingOut}
    />}
  </SafeAreaView>;
}

export default function App() {
  return <SafeAreaProvider><CloudVPN/></SafeAreaProvider>;
}

function makeStyles(theme: Theme) {
  return StyleSheet.create({
    fill: {flex: 1},
    screen: {flex: 1, backgroundColor: theme.background},
    centered: {flexGrow: 1, justifyContent: 'center', alignItems: 'center', padding: 20, gap: 12},
    loginCard: {
      width: '100%', maxWidth: 430, borderRadius: 18, borderWidth: 1, borderColor: theme.border,
      backgroundColor: theme.card, padding: 20, gap: 12,
    },
    brand: {fontSize: 16, color: theme.accent, fontWeight: '700'},
    title: {fontSize: 30, color: theme.text, fontWeight: '700'},
    label: {fontSize: 14, color: theme.text, fontWeight: '600'},
    field: {
      minHeight: 48, borderRadius: 9, borderWidth: 1, borderColor: theme.border,
      paddingHorizontal: 12, paddingVertical: 10, fontSize: 16, color: theme.text,
      backgroundColor: theme.background,
    },
    button: {
      minHeight: 44, alignItems: 'center', justifyContent: 'center', paddingHorizontal: 12,
      paddingVertical: 8, borderRadius: 9, borderWidth: 1, borderColor: theme.border,
    },
    primary: {backgroundColor: theme.accent, borderColor: theme.accent},
    buttonLabel: {color: theme.text, fontSize: 14, fontWeight: '600'},
    primaryLabel: {color: theme.buttonText, fontSize: 15, fontWeight: '700'},
    dimmed: {opacity: 0.55},
    error: {color: theme.error, fontSize: 14},
    dashboard: {padding: 20, gap: 16, width: '100%', maxWidth: 680, alignSelf: 'center'},
    muted: {color: theme.muted, fontSize: 14},
    accountRow: {flexDirection: 'row', flexWrap: 'wrap', alignItems: 'center', gap: 10},
    accountDetails: {flex: 1, minWidth: 150, gap: 2},
    card: {borderRadius: 14, backgroundColor: theme.card, padding: 14, gap: 6, borderWidth: 1, borderColor: theme.border},
    sessionHeading: {flexDirection: 'row', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 8},
    sessionTitle: {fontSize: 18, fontWeight: '700', color: theme.text},
    badge: {fontSize: 12, color: theme.accent, backgroundColor: theme.badge, borderRadius: 10, paddingHorizontal: 8, paddingVertical: 4},
  });
}
