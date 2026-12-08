import React, { useCallback, useEffect, useRef } from 'react';
import { Trans } from 'react-i18next';
import { useDispatch } from 'react-redux';
import { TOAST_TIMEOUTS } from '../../helpers/constants';

import { removeToast } from '../../actions';

interface ToastProps {
    id: string;
    message: string;
    type: string;
    options?: object;
    updatedAt?: number;
}

const Toast = ({ id, message, type, options, updatedAt }: ToastProps) => {
    const dispatch = useDispatch();
    const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

    const clearRemoveToastTimeout = useCallback(() => {
        if (timerRef.current !== null) {
            clearTimeout(timerRef.current);
            timerRef.current = null;
        }
    }, []);

    const removeCurrentToast = useCallback(() => {
        clearRemoveToastTimeout();
        dispatch(removeToast(id));
    }, [clearRemoveToastTimeout, dispatch, id]);

    const setRemoveToastTimeout = useCallback(() => {
        clearRemoveToastTimeout();
        const timeout = TOAST_TIMEOUTS[type] || 5000;
        timerRef.current = setTimeout(removeCurrentToast, timeout);
    }, [clearRemoveToastTimeout, removeCurrentToast, type]);

    useEffect(() => {
        setRemoveToastTimeout();
        return () => clearRemoveToastTimeout();
    }, [clearRemoveToastTimeout, setRemoveToastTimeout, updatedAt]);

    return (
        <div
            className={`toast toast--${type}`}
            onMouseOver={clearRemoveToastTimeout}
            onMouseOut={setRemoveToastTimeout}>
            <span className="toast__icon" aria-hidden="true">
                {type === 'success' && (
                    <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round">
                        <polyline points="20 6 9 17 4 12" />
                    </svg>
                )}
                {type !== 'success' && (
                    <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round">
                        <circle cx="12" cy="12" r="10" />
                        <line x1="12" y1="8" x2="12" y2="12" />
                        <line x1="12" y1="16" x2="12.01" y2="16" />
                    </svg>
                )}
            </span>
            <p className="toast__content">
                <Trans i18nKey={message} {...options} />
            </p>

            <button type="button" className="toast__dismiss" onClick={removeCurrentToast}>
                <svg
                    fill="none"
                    width="14"
                    height="14"
                    stroke="currentColor"
                    strokeWidth="2"
                    strokeLinecap="round"
                    viewBox="0 0 24 24">
                    <path d="M18 6L6 18M6 6l12 12" />
                </svg>
            </button>
        </div>
    );
};

export default Toast;
