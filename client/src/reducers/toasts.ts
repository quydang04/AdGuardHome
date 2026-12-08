import { handleActions } from 'redux-actions';
import { nanoid } from 'nanoid';

import { addErrorToast, addNoticeToast, addSuccessToast } from '../actions/toasts';
import { removeToast } from '../actions';
import { TOAST_TYPES } from '../helpers/constants';

const MAX_VISIBLE_TOASTS = 3;

const appendToast = (
    state: any,
    toast: { id: string; message: string; options?: any; type: string; updatedAt: number },
) => {
    const existing = Array.isArray(state.notices) ? state.notices : [];
    const sameIdx = existing.findIndex(
        (item: any) => item.message === toast.message && item.type === toast.type,
    );
    if (sameIdx !== -1) {
        // Update timestamp in place so CSSTransition keeps the same key and never hops.
        const updated = existing.map((item: any, idx: number) =>
            idx === sameIdx ? { ...item, options: toast.options, updatedAt: toast.updatedAt } : item,
        );
        return { ...state, notices: updated };
    }
    const trimmed = existing.slice(-(MAX_VISIBLE_TOASTS - 1));
    return { ...state, notices: [...trimmed, toast] };
};

const formatErrorToastMessage = (err: any): string => {
    if (err === null || err === undefined) {
        return '';
    }
    return (err instanceof Error ? err.message : String(err)).replace(/^Error:\s*/i, '').trim();
};

const toasts = handleActions(
    {
        [addErrorToast.toString()]: (state: any, { payload }: any) => {
            const message = formatErrorToastMessage(payload.error);
            console.error(payload.error);

            return appendToast(state, {
                id: nanoid(),
                message,
                options: payload.options,
                type: TOAST_TYPES.ERROR,
                updatedAt: Date.now(),
            });
        },
        [addSuccessToast.toString()]: (state: any, { payload }: any) => {
            const { message, options } =
                typeof payload === 'string'
                    ? { message: payload, options: undefined }
                    : {
                          message: payload?.message,
                          options: payload?.options,
                      };

            return appendToast(state, {
                id: nanoid(),
                message,
                options,
                type: TOAST_TYPES.SUCCESS,
                updatedAt: Date.now(),
            });
        },
        [addNoticeToast.toString()]: (state: any, { payload }: any) => {
            return appendToast(state, {
                id: nanoid(),
                message: payload.error.toString(),
                options: payload.options,
                type: TOAST_TYPES.NOTICE,
                updatedAt: Date.now(),
            });
        },
        [removeToast.toString()]: (state: any, { payload }: any) => {
            const filtered = state.notices.filter((notice: any) => notice.id !== payload);
            const newState = { ...state, notices: filtered };
            return newState;
        },
    },
    { notices: [] },
);

export default toasts;
