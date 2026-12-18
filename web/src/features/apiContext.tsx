import {createContext, useContext} from 'react'
import {api, type Api} from '../api/index.ts'

/** 預設是 VITE_API_MODE 選出來的那一份；測試可以用 Provider 換成別的。 */
export const ApiContext = createContext<Api>(api)
export const useApi = () => useContext(ApiContext)
