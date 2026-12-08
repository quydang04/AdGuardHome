import React, { useEffect, useState } from 'react';

import { HashRouter, Route, Switch, useLocation } from 'react-router-dom';
import LoadingBar from 'react-redux-loading-bar';
import { hot } from 'react-hot-loader/root';
import { CSSTransition, TransitionGroup } from 'react-transition-group';

import 'react-table/react-table.css';
import '../ui/Tabler.css';
import '../ui/ReactTable.css';
import './index.css';

import { shallowEqual, useDispatch, useSelector } from 'react-redux';
import Toasts from '../Toasts';
import Footer from '../ui/Footer';
import Status from '../ui/Status';
import UpdateTopline from '../ui/UpdateTopline';
import UpdateOverlay from '../ui/UpdateOverlay';
import EncryptionTopline from '../ui/EncryptionTopline';
import Icons from '../ui/Icons';
import i18n from '../../i18n';

import Loading from '../ui/Loading';
import { FILTERS_URLS, MENU_URLS, SETTINGS_URLS, DASHBOARD_STATS_URLS, THEMES } from '../../helpers/constants';

import { getLogsUrlParams, setHtmlLangAttr, setUITheme } from '../../helpers/helpers';

import Sidebar from '../Sidebar';
import MobileHeader from '../Sidebar/MobileHeader';

import { getClients, getDhcpStatus, getDnsStatus, getTimerStatus } from '../../actions';
import { getStats } from '../../actions/stats';
import { getFilteringStatus } from '../../actions/filtering';
import { getRewritesList } from '../../actions/rewrites';
import { getDnsConfig } from '../../actions/dnsConfig';
import { getAccessList } from '../../actions/access';
import { getTlsStatus } from '../../actions/encryption';

import Dashboard from '../../containers/Dashboard';
import TopStatsPage from '../Dashboard/TopStatsPage';
import SetupGuide from '../../containers/SetupGuide';
import SystemOverview from '../../containers/SystemOverview';
import About from '../About';
import Settings from '../../containers/Settings';
import Dns from '../../containers/Dns';
import Encryption from '../../containers/Encryption';
import Notifications from '../../containers/Notifications';
import ClusterSync from '../Settings/ClusterSync';

import Dhcp from '../Settings/Dhcp';
import Clients from '../../containers/Clients';
import DnsBlocklist from '../../containers/DnsBlocklist';
import DnsAllowlist from '../../containers/DnsAllowlist';
import DnsRewrites from '../../containers/DnsRewrites';
import CustomRules from '../../containers/CustomRules';

import Services from '../Filters/Services';

import Logs from '../Logs';
import ProtectionTimer from '../ProtectionTimer';
import ConfirmModalHost from '../ui/ConfirmModal';
import { RootState } from '../../initialState';

const ROUTES = [
    {
        path: MENU_URLS.root,
        component: Dashboard,
        exact: true,
    },
    {
        path: [
            DASHBOARD_STATS_URLS.topClients,
            DASHBOARD_STATS_URLS.topQueriedDomains,
            DASHBOARD_STATS_URLS.topBlockedDomains,
            DASHBOARD_STATS_URLS.topUpstreams,
            DASHBOARD_STATS_URLS.upstreamAvgTime,
            DASHBOARD_STATS_URLS.blockedReasons,
        ],
        component: TopStatsPage,
        exact: true,
    },
    {
        path: [`${MENU_URLS.logs}${getLogsUrlParams(':search?', ':response_status?')}`, MENU_URLS.logs],
        component: Logs,
    },
    {
        path: MENU_URLS.guide,
        component: SetupGuide,
    },
    {
        path: MENU_URLS.about,
        component: About,
    },
    {
        path: MENU_URLS.systemOverview,
        component: SystemOverview,
    },
    {
        path: SETTINGS_URLS.settings,
        component: Settings,
    },
    {
        path: SETTINGS_URLS.dns,
        component: Dns,
    },
    {
        path: SETTINGS_URLS.encryption,
        component: Encryption,
    },
    {
        path: SETTINGS_URLS.notifications,
        component: Notifications,
    },
    {
        path: SETTINGS_URLS.sync,
        component: ClusterSync,
    },
    {
        path: SETTINGS_URLS.dhcp,
        component: Dhcp,
    },
    {
        path: SETTINGS_URLS.clients,
        component: Clients,
    },
    {
        path: FILTERS_URLS.dns_blocklists,
        component: DnsBlocklist,
    },
    {
        path: FILTERS_URLS.dns_allowlists,
        component: DnsAllowlist,
    },
    {
        path: FILTERS_URLS.dns_rewrites,
        component: DnsRewrites,
    },
    {
        path: FILTERS_URLS.custom_rules,
        component: CustomRules,
    },
    {
        path: FILTERS_URLS.blocked_services,
        component: Services,
    },
];

const RoutesWithTransition = ({ processing, isCoreRunning }: { processing: boolean; isCoreRunning: boolean }) => {
    const location = useLocation();

    if (processing || !isCoreRunning) {
        return null;
    }

    return (
        <TransitionGroup component={null}>
            <CSSTransition key={location.pathname} classNames="page" timeout={260} unmountOnExit>
                <Switch location={location}>
                    {ROUTES.map((route, index) => (
                        <Route key={index} exact={route.exact} path={route.path} component={route.component} />
                    ))}
                </Switch>
            </CSSTransition>
        </TransitionGroup>
    );
};

const AppContent = () => {
    const dispatch = useDispatch();
    const [isMobileNavOpen, setIsMobileNavOpen] = useState(false);
    const { language, isCoreRunning, isUpdateAvailable, processing, theme } = useSelector<
        RootState,
        RootState['dashboard']
    >((state) => state.dashboard, shallowEqual);

    const { processing: processingEncryption } = useSelector<RootState, RootState['encryption']>(
        (state) => state.encryption,
        shallowEqual,
    );

    const updateAvailable = isCoreRunning && isUpdateAvailable;

    useEffect(() => {
        dispatch(getDnsStatus());

        const handleVisibilityChange = () => {
            if (document.visibilityState === 'visible') {
                dispatch(getTimerStatus());
            }
        };

        document.addEventListener('visibilitychange', handleVisibilityChange);

        return () => {
            document.removeEventListener('visibilitychange', handleVisibilityChange);
        };
    }, []);

    useEffect(() => {
        if (processing || !isCoreRunning || typeof EventSource === 'undefined') {
            return undefined;
        }

        let source: EventSource | null = null;
        let reloadTimer: ReturnType<typeof setTimeout> | null = null;
        let closed = false;

        const scheduleAppRefresh = () => {
            if (reloadTimer) {
                clearTimeout(reloadTimer);
            }
            reloadTimer = setTimeout(() => {
                dispatch(getDnsStatus());
                dispatch(getDnsConfig());
                dispatch(getFilteringStatus());
                dispatch(getRewritesList());
                dispatch(getClients());
                dispatch(getAccessList());
                dispatch(getStats());
                dispatch(getDhcpStatus());
                dispatch(getTlsStatus());
            }, 250);
        };

        const connect = () => {
            if (closed) {
                return;
            }
            source = new EventSource('control/sync/events');
            source.addEventListener('open', () => {
                window.dispatchEvent(new CustomEvent('agh:sync-sse-state', { detail: { connected: true } }));
            });
            source.addEventListener('sync', (ev: MessageEvent) => {
                let topic = 'sync';
                try {
                    const parsed = JSON.parse(ev.data || '{}');
                    if (parsed?.topic) {
                        topic = parsed.topic;
                    }
                } catch {
                    // ignore malformed payload
                }
                if (topic === 'init') {
                    window.dispatchEvent(new CustomEvent('agh:sync-sse-state', { detail: { connected: true } }));
                    return;
                }
                window.dispatchEvent(new CustomEvent('agh:sync-updated', { detail: { topic } }));
                if (topic === 'all') {
                    scheduleAppRefresh();
                }
            });
            source.onerror = () => {
                window.dispatchEvent(new CustomEvent('agh:sync-sse-state', { detail: { connected: false } }));
            };
        };

        connect();

        return () => {
            closed = true;
            if (reloadTimer) {
                clearTimeout(reloadTimer);
            }
            if (source) {
                source.close();
            }
        };
    }, [dispatch, isCoreRunning, processing]);

    const setLanguage = () => {
        if (processing || !language) {
            return;
        }

        i18n.changeLanguage(language);
        setHtmlLangAttr(language);
    };

    useEffect(() => {
        setLanguage();
    }, [language]);

    const handleAutoTheme = (e: any, accountTheme: any) => {
        if (accountTheme !== THEMES.auto) {
            return;
        }

        if (e.matches) {
            setUITheme(THEMES.dark);
        } else {
            setUITheme(THEMES.light);
        }
    };

    useEffect(() => {
        if (theme !== THEMES.auto) {
            setUITheme(theme);

            return;
        }

        const colorSchemeMedia = window.matchMedia('(prefers-color-scheme: dark)');
        setUITheme(theme);

        const onSchemeChange = (e: MediaQueryListEvent) => {
            handleAutoTheme(e, theme);
        };

        if (colorSchemeMedia.addEventListener !== undefined) {
            colorSchemeMedia.addEventListener('change', onSchemeChange);
            return () => colorSchemeMedia.removeEventListener('change', onSchemeChange);
        }

        // Deprecated addListener for older versions of Safari.
        colorSchemeMedia.addListener(onSchemeChange);
        return () => colorSchemeMedia.removeListener(onSchemeChange);
    }, [theme]);

    const reloadPage = () => {
        window.location.reload();
    };

    return (
        <div className="app-layout">
            <Sidebar
                isMobileOpen={isMobileNavOpen}
                closeMobile={() => setIsMobileNavOpen(false)}
            />

            <div className="app-main">
                <MobileHeader
                    onToggleNav={() => setIsMobileNavOpen((prev) => !prev)}
                />

                {updateAvailable && (
                    <>
                        <UpdateTopline />
                        <UpdateOverlay />
                    </>
                )}

                {!processingEncryption && <EncryptionTopline />}

                <LoadingBar className="loading-bar" updateTime={1000} />

                <ProtectionTimer />
                <ConfirmModalHost />

                <main className="app-content">
                    {processing && <Loading />}

                    {!isCoreRunning && (
                        <div className="row row-cards">
                            <div className="col-lg-12">
                                <Status reloadPage={reloadPage} message="dns_start" />

                                <Loading />
                            </div>
                        </div>
                    )}

                    <RoutesWithTransition processing={processing} isCoreRunning={isCoreRunning} />
                </main>

                <Footer />
            </div>

            <Toasts />

            <Icons />
        </div>
    );
};

const App = () => (
    <HashRouter hashType="noslash">
        <AppContent />
    </HashRouter>
);

export default hot(App);
