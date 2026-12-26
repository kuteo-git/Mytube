import type { Dictionary } from './en'

/**
 * Tiếng Việt.
 *
 * Typed as `Dictionary`, so a key that exists in English and not here is a
 * compile error rather than a word that quietly renders in English.
 *
 * ## How this is written
 *
 * Not converted sentence by sentence. Vietnamese drops the subject wherever the
 * context carries it, and English does not — so "they belong to the whole
 * household. This cannot be undone" becomes "chúng là của cả nhà. Xoá rồi
 * không lấy lại được", which says the same thing in the way somebody would
 * actually say it. Carrying every "they", "this" and "it" across is the surest
 * sign of a machine.
 *
 * The register is "bạn", and it is usually left out too: "Videos you saved"
 * is "Video đã lưu", not "Các video mà bạn đã lưu".
 *
 * Technical names stay in English — Equalizer, HLS, Remux, Reverb, Preamp.
 * Somebody opening the equaliser already knows the word, and "bộ chỉnh âm"
 * teaches nobody anything. The sentences around them are translated.
 */
export const vi: Dictionary = {
  common: {
    mediaRootUnavailable: 'Không thấy ổ đĩa chứa video. Kiểm tra xem đã cắm chưa.',
    deleteSelf: 'Chuyển sang hồ sơ khác rồi mới xoá được hồ sơ này.',
    deleteLast: 'Đây là hồ sơ duy nhất. Thêm một hồ sơ khác rồi mới xoá được.',
    cancel: 'Huỷ',
    create: 'Tạo',
    rename: 'Đổi tên',
    save: 'Lưu',
    saved: 'Đã lưu',
    retry: 'Thử lại',
    delete: 'Xoá',
    loading: 'Đang tải…',
    loadMore: 'Xem thêm',
    close: 'Đóng',
    back: 'Quay lại',
    moreOptions: 'Tuỳ chọn khác',
    moreActions: 'Thao tác khác',
  },

  nav: {
    home: 'Trang chủ',
    saved: 'Đã lưu',
    history: 'Đã xem',
    storage: 'Ổ đĩa',
    settings: 'Cài đặt',
    activity: 'Hoạt động',
    subscriptions: 'Kênh đăng ký',
    searchChannels: 'Tìm kênh',
    noChannelsMatch: 'Không có kênh nào khớp',
    youtubeAccount: 'Tài khoản YouTube',
    watchLater: 'Xem sau',
    playlists: 'Danh sách phát',
    account: 'Tài khoản',
    toggleSidebar: 'Ẩn/hiện menu',
    searchPlaceholder: 'Tìm trong thư viện',
    clearSearch: 'Xoá ô tìm kiếm',
    homeFeed: 'Trang chủ',
    topics: 'Chủ đề',
    profile: 'Hồ sơ',
    charts: 'Bảng xếp hạng',
    films: 'Phim',
  },

  agentSettings: {
    title: 'Trợ lý tìm kiếm',
    description:
      'Model mà app và trang web này hỏi khi ai đó tìm bằng lời của mình, hay hỏi về video đang xem: nó lên kế hoạch tìm và trả lời một hai câu. Tìm kiếm thường không cần tới phần này.',
    searched: 'Đã tìm: {{query}}',
    savedNextQuestion: 'Đã lưu. Câu hỏi tới sẽ dùng cái này.',
    searchByAgent: 'Tìm bằng trợ lý',
    searchByAgentHint: 'Trên trình duyệt này: gõ vào ô tìm kiếm là hỏi bằng lời của bạn. Tắt: trang tìm kiếm như cũ.',
  },
  agent: {
    title: 'Hỏi trợ lý',
    hint: 'Hôm nay xem gì?',
    placeholder: 'Hỏi bằng lời của bạn…',
    send: 'Gửi',
    looking: 'Đang tìm…',
    failed: 'Không hỏi được trợ lý.',
    retry: 'Thử lại',
    fallback: 'Mình tìm đúng theo chữ bạn gõ.',
    filmFound: 'Có “{{name}}” trong thư viện.',
    filmMissing: 'Thư viện chưa có “{{name}}”.',
    channelMissing: 'Không thấy kênh “{{name}}”.',
    nothing: 'Không tìm thấy gì.',
    byKeyword: 'Tìm theo từ khóa: {{query}}',
    channelVideos: '{{count}} video về chủ đề này',
    saysAt: 'Nói ở phút {{time}}',
    empty: 'Hỏi video, phim, kênh, thời tiết, hay đèn trong nhà.',
    openCard: 'Mở số {{number}}',
    ask: 'Hỏi',
    askVideo: 'Hỏi về video này',
    askVideoPlaceholder: 'Hỏi về video này…',
    askVideoHint: 'Tóm tắt, đoạn gay cấn, vừa nói gì: trợ lý đọc phụ đề tới chỗ bạn đang xem.',
    close: 'Đóng',
    clear: 'Xoá',
    goTo: 'Tới {{time}}',
    chapters: 'Chương',
    chipSummary: 'Tóm tắt tới đây',
    chipGripping: 'Đoạn nào gay cấn nhất',
    chipJustSaid: 'Vừa nói gì vậy?',
    chipChapters: 'Mục lục',
    chipComments: 'Bình luận nói gì',
    chipWholeStory: 'Kể hết luôn',
  },
  agentTools: {
    title: 'Công cụ của trợ lý',
    description:
      'Những gì trợ lý tìm kiếm được dùng ngoài thư viện. Plugin tắt thì không chạy; công cụ tắt thì model không bao giờ được đưa.',
    loading: 'Đang hỏi các plugin…',
    couldNotLoad: 'Không đọc được danh sách plugin.',
    couldNotSave: 'Chưa lưu được. Thử lại nhé.',
    none: 'Chưa có plugin nào (data/agent-plugins.json).',
    off: 'Đang tắt',
    connected: 'Đã kết nối',
    starting: 'Chưa chạy',
    notAnswering: 'Không trả lời: {{error}}',
    household: 'Dịch vụ trong nhà',
    homeAssistant: 'Home Assistant',
    homeAssistantAssist: 'Home Assistant (entity của Assist, cách cũ)',
    weather: 'Thời tiết',
    powerOutage: 'Lịch cúp điện',
    lunarDate: 'Âm lịch',
    haFind: 'Tìm thiết bị',
    haState: 'Xem trạng thái thiết bị',
    haControl: 'Điều khiển thiết bị',
  },

  haSettings: {
    title: 'Home Assistant',
    description:
      'Ngôi nhà, cho trợ lý tìm kiếm, cài giống R1 Control. Các thiết bị bên dưới mang tên cả nhà hay gọi, nên "tắt đèn nhà tắm" là tắt ngay; entity khác thì trợ lý vẫn tự tìm được.',
    address: 'Địa chỉ',
    token: 'Token',
    tokenHint: 'Token dài hạn tạo trong hồ sơ Home Assistant.',
    asksFirst: 'Hỏi lại trước khi điều khiển',
    asksFirstHint: 'Tắt thì "tắt đèn" là tắt luôn, như R1.',
    fetch: 'Lấy thiết bị',
    fetching: 'Đang lấy…',
    answered: 'Home Assistant đã trả lời: {{count}} entity ({{ms}} ms).',
    notAnswering: 'Home Assistant không trả lời: {{error}}',
    searchPlaceholder: 'Tìm entity theo tên, id hoặc phòng',
    add: 'Thêm',
    added: 'Đã thêm',
    more: 'Còn {{count}} cái nữa: gõ thêm chữ.',
    devices: 'Thiết bị đã đặt tên ({{count}})',
    devicesHint: 'Phòng, tên cả nhà hay gọi, và entity. Thêm từ danh sách ở trên hoặc tự gõ.',
    location: 'Phòng',
    name: 'Tên',
    entity: 'Entity',
    addTyped: 'Thêm thiết bị này',
    remove: 'Xoá {{name}}',
    saved: 'Đã lưu. Trợ lý dùng từ câu hỏi tới.',
  },


  plexSettings: {
    title: 'Plex',
    description: 'Phim của cả nhà lấy từ Plex. Mục Phim hiện trong menu khi Plex trả lời.',
    address: 'Địa chỉ Plex',
    addressHint: 'Địa chỉ mà máy chủ Mytube gọi tới Plex, cổng 32400. Plex chạy cùng máy Mac với máy chủ: http://127.0.0.1:32400. Plex ở máy khác: địa chỉ của máy đó trong mạng nhà.',
    token: 'Token Plex',
    tokenSaved: '•••• đã lưu',
    tokenHint: 'Trong Plex Web, mở ⋯ của một phim → Get Info → View XML: token nằm cuối địa chỉ, sau X-Plex-Token=',
    connected: 'Đã kết nối',
    notAnswering: 'Đã lưu, nhưng Plex không trả lời',
    notSet: 'Chưa cài',
    refusedAddress: 'Địa chỉ phải bắt đầu bằng http:// hoặc https://',
    refusedToken: 'Plex từ chối token này',
    unreachable: 'Plex không trả lời ở địa chỉ này',
    failed: 'Không lưu được. Thử lại.',
    disconnect: 'Ngắt kết nối',
  },
  films: {
    play: 'Phát',
    resume: 'Xem tiếp',
    playEpisode: 'Phát {{code}}',
    resumeEpisode: 'Xem tiếp {{code}}',
    markWatched: 'Đánh dấu đã xem',
    markUnwatched: 'Đánh dấu chưa xem',
    watched: 'Đã xem',
    deleteTitle: 'Xoá “{{title}}”?',
    deleteDetail: 'Tệp phim sẽ bị xoá khỏi ổ đĩa của máy chủ. Không thể hoàn tác.',
    deleteFailed: 'Không xoá được. Plex đã bật “Cho phép xoá media” chưa?',
    deleted: 'Đã xoá “{{title}}”',
    cast: 'Diễn viên & đoàn phim',
    directedBy: 'Đạo diễn',
    season: 'Phần {{n}}',
    episodes: '{{count}} tập',
    technical: 'Thông tin kỹ thuật',
    videoTrack: 'Hình',
    subtitleTracks: 'Phụ đề',
    pageFailed: 'Không tải được phim này.',
    quality: 'Chất lượng',
    qualityOriginal: 'Gốc',
    audioTrack: 'Âm thanh',
    moreInfo: 'Thông tin',
    searchHint: 'Tìm phim',
    noMatch: 'Không có phim nào khớp',
    otherGenre: 'Khác',
    episodeCode: 'P{{season}} · T{{number}}',
    oneSeason: '1 phần',
    seasons: '{{count}} phần',
    lengthHours: '{{h}} giờ {{m}} phút',
    lengthMinutes: '{{m}} phút',
    continue: 'Tiếp tục xem',
    noLibrary: 'Chưa có thư viện phim',
    noLibraryDetail: 'Máy chủ chưa kết nối Plex để lấy phim.',
    empty: 'Thư viện trống',
    emptyDetail: 'Phim thêm vào Plex sẽ hiện ở đây.',
    failed: 'Không tải được danh sách phim.',
  },

  charts: {
    topVideos: 'Top MV',
    daily: 'Hằng ngày',
    topSongs: 'Top bài hát',
    vn: 'Việt Nam',
    global: 'Toàn cầu',
    us: 'Mỹ',
    region: 'Quốc gia',
    playAll: 'Phát tất cả',
    updated: 'Cập nhật {{ago}}',
    new: 'MỚI',
    up: 'Lên {{places}} hạng',
    down: 'Xuống {{places}} hạng',
    same: 'Giữ hạng',
    queueLabel: '{{chart}} · {{region}}',
    couldNotLoad: 'Không tải được bảng này.',
  },

  playlists: {
    saveTo: 'Lưu vào playlist',
    newPlaylist: 'Playlist mới',
    namePlaceholder: 'Tên',
    count: '{{count}} video',
    removeFrom: 'Bỏ khỏi playlist',
    deleteTitle: 'Xoá playlist này?',
    deleteDetail: 'Video vẫn ở trong thư viện; chỉ bộ sưu tập bị xoá.',
    empty: 'Playlist này chưa có gì.',
    emptyDetail: 'Dùng "Lưu vào playlist" ở bất kỳ video nào.',
    noneYet: 'Chưa có playlist nào.',
    noneYetDetail: 'Tạo từ một video bất kỳ, hoặc bằng nút ở trên.',
  },

  chips: {
    all: 'Tất cả',
    missed: 'Bỏ lỡ',
    live: 'Trực tiếp',
    scrollLeft: 'Cuộn danh mục sang trái',
    scrollRight: 'Cuộn danh mục sang phải',
  },

  search: {
    placeholder: 'Tìm trong thư viện',
    clear: 'Xoá ô tìm kiếm',
    toggleSidebar: 'Ẩn/hiện menu',
  },

  profiles: {
    // "Who this browser is" — a Vietnamese sentence would not start with a
    // question word here; it states what the setting is for.
    whoIsThis:
      'Máy này đang là ai. Kênh đăng ký, lịch sử xem và gợi ý là của riêng từng người; kho video thì dùng chung.',    keepsSeparate: 'Giữ kênh đăng ký, lịch sử xem và gợi ý tách riêng cho từng người. Kho video thì dùng chung.',

    enterName: 'Nhập tên',
    couldNotAdd: 'Không thêm được tên này',
    newProfileName: 'Tên hồ sơ mới',
    deleteTitle: 'Xoá {{name}}?',
    counting: 'Đang đếm những gì thuộc về hồ sơ này…',
    couldNotRead: 'Không đọc được những gì thuộc về hồ sơ này.',
    couldNotDelete: 'Không xoá được hồ sơ này.',
    removesFor: 'Sẽ xoá, chỉ của {{name}}:',
    nothingYet: 'Hồ sơ này chưa xem hay lưu gì cả.',
    // The reassurance matters as much as the warning, so it is written rather
    // than converted: "video và kênh thì vẫn còn" is how somebody would say it.
    librarySurvives:
      'Video và kênh thì vẫn còn — chúng là của cả nhà. Xoá rồi không lấy lại được.',
    deleting: 'Đang xoá…',
    counts: {
      subscriptions: 'kênh đăng ký',
      watched: 'video đã xem',
      playlists: 'danh sách phát',
      reactions: 'lượt thích và không thích',
      saved: 'video đã lưu',
      watchLater: 'trong Xem sau',
      comments: 'bình luận',
    },
  },

  card: {
    watched: 'Đã xem',
    unsave: 'Bỏ lưu',
    onYouTube: 'Trên YouTube',
    live: 'TRỰC TIẾP',
    suggested: 'Gợi ý',
    markWatched: 'Đánh dấu đã xem',
    markedWatched: 'Đã đánh dấu là đã xem',
    notInterested: 'Không quan tâm',
    removed: 'Đã xoá khỏi đĩa — bấm để tải lại',
    couldNotOpen: 'Không mở được video này.',
  },

  language: {
    label: 'Ngôn ngữ',
  },

  pages: {
    home: {
      continueWatching: 'Xem tiếp',
    },
    history: { title: 'Video đã xem' },
    saved: { title: 'Video đã lưu' },
    watch: { notFound: 'Không tìm thấy video.' },
    channel: {
      notFound: 'Không tìm thấy kênh.',
      sort: 'Sắp xếp video',
      unreachable: 'Không kết nối được YouTube để lấy danh sách của kênh này.',
      noUploads: 'Kênh này chưa đăng video nào.',
    },
    search: {
      fromLink: 'Video từ một đường dẫn',
      inLibrary: 'Có trong thư viện',
      noMatches: 'Không có gì khớp.',
      youtubeUnreachable: 'Không kết nối được YouTube.',
      noMore: 'Hết kết quả.',
    },
    activity: {
      historyCleared: 'Đã xoá lịch sử quét',
      scanNow: 'Quét ngay',
      neverScanned: 'Chưa quét lần nào.',
    },
    storage: {
      softCeiling: 'Đầy thì xoá cái cũ nhất trước',
      freeOnDisk: 'Còn trống',
      videosOnDisk: 'Video trên đĩa',
      nextRemoved: 'Sẽ xoá tiếp',
    },
    watchLater: {
      title: 'Xem sau',
      // "signed you out" — the passive would be stiff in Vietnamese; this says
      // who did what, which is how somebody would tell you.
      signedOut:
        'YouTube đã đăng xuất bạn nên danh sách này không được cập nhật nữa. Dán lại cookie trong phần Cài đặt.',
      empty:
        'Chưa có gì ở đây. Đây là bản sao danh sách Xem sau trên YouTube, được lấy về mỗi lần quét tài khoản.',
    },
    playlists: {
      wontOpen: 'YouTube không mở được cái này',
      waitingSession: 'Đang chờ phiên đăng nhập YouTube',
      notReadYet: 'Chưa đọc',
      wontOpenLong:
        'YouTube có liệt kê danh sách này nhưng không mở được — nó báo "danh sách phát không tồn tại". Không có cách nào sửa từ đây; đã hỏi một lần rồi thôi.',
      notReadYetLong:
        'Danh sách này chưa được lấy về từ YouTube. Nó sẽ đầy dần ở một trong những lần quét tài khoản sắp tới.',
      emptyUpstream: 'Danh sách này trống trên YouTube.',
    },
  },

  settings: {
    feedMix: {
      // Written as three sentences the way somebody would say it, not as one
      // long clause with three parentheses hanging off it.
      explainer:
        'Ba phần này chia nhau {{adjustable}}% của trang. Phần còn lại để dành cho video bạn đang xem dở ({{continue}}%), video đã xem xong mà có thể muốn xem lại ({{rewatch}}%), và video mới của các kênh bạn theo dõi ({{fresh}}%). Ba cái đó không phải là sở thích — hai cái đầu là lịch sử xem của bạn, cái cuối là cách bạn biết một kênh vừa đăng bài — nên không chia ở đây.',
      resetToDefault: 'Về mặc định',
      defaults: 'Mặc định',
      ofWindow: '{{count}} trên {{window}}',
      title: 'Trang chủ',
      couldNotRead:
        'Không đọc được tỉ lệ hiện tại. Có thể gateway đang chạy bản cũ chưa có cài đặt này.',
      // "add up to one page" — Vietnamese says it as sharing one page, which is
      // clearer than the arithmetic image.
      intro:
        'Video mới trên trang chủ lấy từ đâu. Ba phần này chia nhau một trang, nên tăng phần này là giảm hai phần kia.',
      subscribed: 'Kênh bạn theo dõi',
      affinity: 'Thêm thứ bạn hay xem',
      affinityHint: 'Kênh bạn chưa đăng ký, về những chủ đề bạn hay quay lại.',
      discovery: 'Thứ gì đó mới',
      discoveryHint: 'Ngoài những chủ đề quen thuộc. Để 0 thì không hiện cái nào.',
      savedRebuilt: 'Đã lưu — trang chủ đã dựng lại.',
      couldNotSave: 'Không lưu được. Gateway có đang chạy không?',
      emptyBucket: 'Hiện thư viện không có gì hợp phần này, nên chỗ của nó dồn cho hai phần kia.',
      thin: 'Chỉ có {{count}} video hợp phần này, nên để tỉ lệ lớn thì hoặc lặp lại chúng, hoặc phải với sâu xuống cuối danh sách.',
    },    ranking: {
      sessionBlend: {
        label: 'Bám theo thứ bạn đang xem',
        hint: 'Vài video trong buổi xem này nặng bao nhiêu so với cả lịch sử xem. Để 0 thì trang chủ bỏ qua hôm nay; kéo hết thì gần như thành thanh Xem tiếp.',
      },
      freshSubscribed: {
        label: 'Chỗ dành cho video mới đăng',
        hint: 'Một phần mỗi trang để dành cho video các kênh bạn theo dõi vừa đăng, để video mới không phải tranh chỗ bằng điểm số.',
      },
      freshnessWindow: {
        label: 'Bao lâu thì một video còn được coi là mới',
        hint: 'Cả phần để dành ở trên lẫn phần đẩy tin nóng lên đều dùng con số này.',
      },
      maxAge: {
        label: 'Video cũ nhất mà trang chủ còn hiện',
        hint: 'Video cũ hơn vẫn tìm được qua ô tìm kiếm và trang kênh; chỉ là không chiếm chỗ trên trang chủ.',
      },
      recencyHalfLife: {
        label: 'Video mới tải về mờ đi nhanh cỡ nào',
        hint: 'Video vừa tải về sẽ nằm đầu trang rồi lắng dần. Đây là thời gian để nó mất một nửa phần ưu tiên đó.',
      },
      temperature: {
        label: 'Thứ tự bám sát điểm số cỡ nào',
        hint: 'Thấp thì video điểm cao luôn nằm trên; cao thì mấy video điểm sát nhau đổi chỗ cho nhau giữa các lần vào. Gần 0 thì lần nào mở trang cũng y hệt.',
      },
      poolSize: {
        label: 'Bao nhiêu video được đưa vào bốc',
        hint: 'Chỉ chừng này video mỗi phần được xáo, phần còn lại giữ nguyên thứ tự điểm. Kéo lên cao chính là thứ từng để video điểm âm lọt lên trang đầu.',
      },
      unit: {
        thisSitting: '{{value}}% buổi này',
        ofPage: '{{value}}% mỗi trang',
        hours: '{{value}} giờ',
        days: '{{value}} ngày',
        months: '{{value}} tháng',
        years: '{{value}} năm',
        videos: '{{value}} video',
        plain: '{{value}}',
      },
    },

    advanced: {
      useBuiltIn: 'Dùng giá trị mặc định',
      careful: 'cẩn thận',
      couldNotRead:
        'Không đọc được cài đặt xếp hạng. Có thể gateway đang chạy bản cũ chưa có mấy cái này.',
      intro:
        'Cách trang chủ xếp hạng, chứ không phải nó gồm những gì. Cái nào bạn không đặt thì dùng giá trị mặc định, nên để nguyên là nó tự theo kịp khi bộ xếp hạng thay đổi.',
      breaks: 'Kéo xa tới đây có thể làm thứ tự hỏng thấy rõ.',
      builtIn: 'Mặc định: {{value}}',
    },
    storage: {
      title: 'Thư mục thư viện',
      description: 'Nơi lưu video đã tải.',
      couldNotRead: 'Không đọc được cài đặt ổ đĩa.',
      couldNotReach: 'Không kết nối được máy chủ để kiểm thư mục đó.',
      savedRestart:
        'Đã lưu. Khởi động lại app thì mới có tác dụng — ba service đọc cái này lúc khởi động.',
      budgetTitle: 'Giới hạn cache',
      budgetDescription:
        'Dung lượng tối đa cho toàn bộ file cache cộng lại: video, ảnh thu nhỏ, thuyết minh, phụ đề và bản dịch. Khi đầy, thứ nào lâu chưa dùng nhất bị xoá trước, và được tải lại khi cần.',
      budgetSize: 'Dung lượng (GB)',
      budgetInvalid: 'Nhập một số từ 1 trở lên.',
      budgetSaved: 'Đã lưu. Có hiệu lực trong vòng một phút.',
      budgetFailed: 'Không lưu được giới hạn.',
      couldNotSaveFolder: 'Không lưu được thư mục đó.',
      savedHere: 'Đã lưu ở đây.',
    },
    model: {
      name: 'tên model',
      chooseFromList: 'Chọn từ danh sách',
      noMatch: 'không khớp',
      reload: 'Tải lại danh sách model',
      type: 'Gõ tên model',
    },
    couldNotSave: 'Không lưu được',
  },

  player: {
    findingStream: 'Đang tìm nguồn phát…',
    loadingVideo: 'Đang tải video…',
    streamFailed: 'Không tải được luồng phát.',
    notStartedYet: 'Buổi phát chưa bắt đầu. Tới giờ là tự chạy.',
    evicted:
      'File đã bị xoá để lấy lại dung lượng, và trên mạng cũng không có nguồn nào phát thẳng được.',
    nothingPlayable: 'Chưa có gì phát được.',
    noFile: 'Chưa có file nào.',
    streaming: 'Đang phát trực tiếp',
    nextVideo: 'Video tiếp theo',
    goToLive: 'Về chỗ đang phát',
    live: 'TRỰC TIẾP',
    // Kept in English: it is what the button is called on every device, and
    // the Vietnamese phrase is longer than the control it labels.
    pictureInPicture: 'Picture in picture',
    fullScreen: 'Toàn màn hình',
    exitFullScreen: 'Thoát toàn màn hình',
    showSuggestions: 'Hiện video gợi ý',
    hideSuggestions: 'Ẩn video gợi ý',
    expand: 'Mở rộng trình phát',
    closePlayer: 'Đóng trình phát',
    readAloud: 'Đọc to',
    vietnameseNarration: 'Lồng tiếng Việt',
    translationStyle: 'Bản dịch',
    styleDraft: 'Nháp',
    styleStandard: 'Chuẩn',
    stylePlayful: 'Lầy',
    styleCrude: 'Bựa',
    unavailable: {
      membersOnly:
        'Video này chỉ dành cho thành viên trên YouTube. Muốn xem thì tham gia kênh bên đó — không tải về thư viện được.',
      private: 'Video này để riêng tư trên YouTube nên không tải được.',
      removed: 'Video này đã bị gỡ khỏi YouTube nên không tải được.',
      generic: 'YouTube không cho lấy video này nên không tải được.',
    },
    speech: {
      notStarted: 'Chưa đọc',
      preparing: 'Đang chuẩn bị giọng đọc…',
      waitingTranslation: 'Đang chờ dịch…',
      unavailable: 'Dịch vụ đọc không phản hồi — đang thử lại',
      ready: 'Giọng đọc đã sẵn sàng',
    },
    translation: {
      notStarted: 'Chưa bắt đầu',
      waitingSettings: 'Đang chờ cài đặt dịch…',
      noModel: 'Chưa chọn model dịch — vào Cài đặt để chọn',
      readingSaved: 'Đang đọc bản dịch đã lưu…',
      loadingSubtitles: 'Đang tải phụ đề…',
      preparingCues: 'Đang chuẩn bị phụ đề…',
      noSubtitles: 'Không có phụ đề',
      alreadyVietnamese: 'Vốn đã là tiếng Việt — không cần dịch',      failedWith: 'Dịch không thành: {{error}}',

      failed: 'Dịch không thành — không nhận được gì',
    },
  },

  comments: {
    count: '{{count}} bình luận',
    noneReturned: 'YouTube không trả về bình luận nào cho video này.',
    couldNotLoad: 'Không tải được bình luận từ YouTube.',
    like: 'Thích bình luận',
    dislike: 'Không thích bình luận',
  },

  description: {
    showMore: '…thêm',
    addedToLibrary: 'Thêm vào thư viện',
    showLess: 'Thu gọn',
  },

  equalizer: {
    offInFullscreen: 'EQ không chạy khi toàn màn hình',
    offWhileStreaming: 'EQ không chạy với luồng này',
    alsoOffInFullscreen: 'Cũng không chạy khi toàn màn hình',
    alsoOffWhileStreaming: 'Cũng không chạy với luồng này',
    preset: 'Cấu hình Equalizer',
    dryWet: 'Độ trộn khô/ướt',
  },

  queue: {
    reorder: 'Kéo {{title}}',
    remove: 'Xoá {{title}}',
    play: 'Phát {{title}}',
    machineVietnamese: 'Tiếng Việt (dịch máy) — dịch trong lúc xem',
    watchLater: 'Xem sau',
    topPlayed: 'Xem nhiều nhất',
  },

  youtubeAccount: {
    installStep: 'Cài <0>Get cookies.txt LOCALLY</0> cho Chrome — bản mà chính FAQ của yt-dlp khuyên dùng.',
    // The name is left in English because it is a name: the wrong extension
    // was pulled from the store as malware, and a translated name names
    // nothing.
    warning: 'Đừng cài "Get cookies.txt" mà thiếu chữ LOCALLY — bản đó đã bị gỡ khỏi store vì là mã độc.',
    disconnect: 'Ngắt kết nối',
    reconnect: 'Kết nối lại',
    summary: '{{subscriptions}} kênh đăng ký, {{playlists}} danh sách phát, {{videos}} video.',
    title: 'Tài khoản YouTube',
    description:
      'Lấy kênh đăng ký, danh sách phát và video đã thích của bạn về thư viện. Tài khoản của bạn, chỉ nằm trên máy này.',
    signedOut: 'Đã đăng xuất — dán lại cookie',
    notConnected: 'Chưa kết nối',
    howTo: 'Mở youtube.com khi đã đăng nhập, bấm vào tiện ích, chọn định dạng Netscape.',
    pasteBelow: 'Dán toàn bộ file xuống dưới.',
    cookiesFile: 'File cookie',
    scanNow: 'Quét ngay',
  },

  narration: {
    notConfigured: 'Chưa đặt dịch vụ giọng nói — vào Cài đặt › Lồng tiếng để thêm.',
    baseURL: 'Nơi tổng hợp giọng nói',
    // Named plainly rather than as a slogan: somebody setting this up needs to
    // know what to paste, and the answer is "the same thing your provider's
    // documentation calls a base URL".
    openaiFormat:
      'Bất cứ thứ gì nói được API audio của OpenAI: chính /v1 của họ, hoặc dịch vụ nào làm theo. Kèm /v1 hay không đều được.',
    modelHint: 'Gửi nguyên xi. Dịch vụ nào không có khái niệm model thì bỏ qua.',
    voiceHint: 'Giọng của trình duyệt này. Chưa chọn thì đọc bằng giọng mặc định của server.',
    voiceDefault: 'Mặc định ({{name}})',
    voiceDefaultUnknown: 'Mặc định',
    voiceOther: 'Khác…',
    voiceTyped: 'Tên giọng mà dịch vụ đọc của bạn dùng',
    voiceNotListed: 'Không có trong danh sách',
    playSample: 'Nghe thử {{name}}',
    stopSample: 'Dừng nghe thử',
    sampleFailed: 'Không phát thử được',
    tryIt:
      'Mở một video rồi quay lại đây để nghe thử — trình phát vẫn chạy ở góc màn hình.',
    voiceVolume: 'Âm lượng giọng đọc',
    voiceVolumeHint: 'Vượt quá 100% được, vì giọng máy đọc nhỏ hơn tiếng phim.',
    videoVolumeWhileSpeaking: 'Âm lượng video khi đang đọc',
  },

  proxySettings: {
    title: 'Proxy',
    description:
      'YouTube chặn theo địa chỉ chứ không theo nội dung yêu cầu — nên khi nó từ chối nhà này, cách duy nhất là hỏi từ nơi khác. Đo tại đây: hỏi thẳng thì lần nào cũng bị từ chối, qua proxy thì lần nào cũng lấy được phụ đề.',
    url: 'Proxy',
    urlHint:
      'Cả địa chỉ trong một dòng, đúng như nhà cung cấp đưa: scheme://user:mật-khẩu@host:port. Dùng được http, https, socks5 và socks5h. Loại giúp được là rotating residential; dải datacenter bị chặn cả cụm.',
    enabled: 'Dùng proxy',
    enabledHint: 'Tắt thì mọi thứ vẫn đi từ nhà như thường. Địa chỉ đã nhập được giữ lại.',
    forCaptions: 'Phụ đề',
    forCaptionsHint: 'Vài chục KB một video. Đây là thứ proxy sinh ra để làm.',
    forListings: 'Metadata và tìm kiếm',
    forListingsHint: 'Quét kênh, tìm kiếm, playlist. Nhỏ, nhưng rất nhiều.',
    forComments: 'Bình luận',
    forCommentsHint: 'Mỗi lần một video, chỉ khi mở ra xem.',
    forMedia: 'Tải và phát video',
    forMediaHint: 'Vài trăm MB một video. Đừng bật nếu chưa rõ vì sao cần.',
    mediaWarning:
      'Video nặng gấp hàng nghìn lần mọi thứ khác ở đây. Một phim có thể tốn nhiều băng thông proxy hơn cả tháng phụ đề. Chỉ bật khi có video không còn cách nào tải được.',
    mediaConfirm: 'Tôi hiểu, cứ bật',
    directAddress: 'Không proxy',
    proxyAddress: 'Qua proxy',
    gotCues: 'Lấy được phụ đề: {{language}}, {{count}} dòng',
    testFailed: 'Không chạy được phép thử.',
    saved: 'Đã lưu.',
  },
  proxyError: {
    proxy_url_missing: 'Nhập địa chỉ proxy trước đã.',
    proxy_url_unparseable: 'Đây không phải địa chỉ đọc được.',
    proxy_url_scheme: 'Phải bắt đầu bằng http://, https://, socks5:// hoặc socks5h://.',
    proxy_url_no_host: 'Địa chỉ thiếu phần host.',
    proxy_unreachable: 'Proxy không tải nổi yêu cầu. Xem lại tên đăng nhập, mật khẩu và cổng.',
    proxy_not_changing_address:
      'Proxy chạy nhưng không đổi địa chỉ, nên YouTube vẫn thấy đúng nhà này. Hỏi nhà cung cấp về endpoint rotating residential.',
    captions_refused: 'Proxy chạy, nhưng YouTube vẫn từ chối địa chỉ này.',
    captions_empty: 'Có trả lời, nhưng không có phụ đề nào trong đó.',
  },
  translationSettings: {
    // Names the endpoint rather than saying "chuẩn OpenAI": somebody plugging
    // in their own service needs to know which of its APIs this uses.
    openaiFormat:
      'Bất cứ thứ gì nói được API chat completions của OpenAI: chính /v1 của họ, hoặc dịch vụ nào làm theo — OmniRouter, một bản chạy nội bộ. Kèm /v1 hay không đều được.',
    description:
      'Nơi dịch phụ đề. Đổi model thì dịch lại từ đầu — bản dịch cũ vẫn giữ, nên đổi qua đổi lại không mất gì.',
    baseURL: 'Base URL',
    apiKey: 'API key',
    noKeyStored: 'Chưa lưu key nào.',
    hideKey: 'Ẩn API key',
    showKey: 'Hiện API key',
    couldNotLoadModels: 'Không tải được danh sách model.',
    testFailed: 'Gọi thử không tới nơi.',
    savedNextBatch: 'Đã lưu. Lượt dịch tới sẽ dùng cái này.',
  },

  coldTranslate: {
    title: 'Dịch sẵn',
    description:
      'Tự dịch phụ đề mọi video mới sang tiếng Việt từ trước, để có sẵn track trước khi ai mở. Dịch nóng, lúc mở video, vẫn giữ nguyên.',
    enabled: 'Tự dịch video mới',
    modelHint:
      'Một model OmniRoute trỏ về model local. Mặc định sub_translation_cold.',
    needed: '{{count}} video cần dịch',
    awaitingCaptions: '{{count}} video mới đang chờ tải phụ đề',
    caughtUp: 'Đã dịch hết video',
    queueTitle: 'Chờ dịch',
    long: 'Trên 40 phút',
    translating: 'Đang dịch',
    lines: '{{done}} / {{total}} dòng · {{pct}}%',
    finishedTitle: 'Đã dịch',
    clear: 'Xoá danh sách đã xong',
    stateDone: 'Xong',
    stateFailed: 'Lỗi',
    stateSkipped: 'Bỏ qua',
    saved: 'Đã lưu.',
  },

  upNext: {
    all: 'Tất cả',
    fromChannel: 'Từ {{name}}',
    nextIn: 'Tiếp theo: {{title}}',
    title: 'Tiếp theo',
    afterList: 'Sau danh sách này',
    nothingQueued: 'Chưa có gì trong hàng chờ',
    expand: 'Mở danh sách tiếp theo',
    collapse: 'Thu danh sách tiếp theo',
    filter: 'Lọc gợi ý',
    playingFromQueue: 'Đang phát từ hàng chờ',
  },

  actions: {
    linkCopied: 'Đã chép link YouTube',
    couldNotCopy: 'Không chép được link',
  },

  storageMode: {
    fromEnvironment: 'Lấy từ biến môi trường — chưa lưu gì.',
  },

  phoneSettings: {
    library: 'Thư viện',
    account: 'Tài khoản',
    preferences: 'Tuỳ chọn',
    settings: 'Cài đặt',
    narration: 'Lồng tiếng',
    translation: 'Dịch',
    advanced: 'Nâng cao',
  },

  settingsMenu: {
    plex: 'Nơi lấy phim của cả nhà',
    feed: 'Video trên Trang chủ lấy từ đâu',
    narration: 'Giọng đọc phụ đề thành tiếng',
    translation: 'Phụ đề tiếng Việt, khi mở video và dịch sẵn',
    search: 'Model đứng sau trợ lý tìm kiếm của app',
    storage: 'Video lưu ở đâu và được dùng bao nhiêu ổ đĩa',
    proxy: 'Địa chỉ khác khi YouTube chặn mạng nhà',
    activity: 'Các lần quét thư viện: lấy về gì, lúc nào',
    advanced: 'Các con số gốc quyết định cách xếp Trang chủ',
  },

  ui: {
    scrollBack: 'Cuộn sang trái',
    scrollForward: 'Cuộn sang phải',
    // No plural: the English version had `job${count !== 1 ? 's' : ''}`, which
    // is a rule that produces "3 côngs việc" in a language that has none.
    percentOfBudget: '{{percent}}% giới hạn',
    writable: 'Ghi được. Còn trống {{free}}, đã có sẵn {{count}} video.',
    fits: 'Có {{count}} video hợp phần này.',
    viewMore: 'Xem thêm ({{count}})',
    playingFrom: 'Đang phát từ {{name}}',
    keyStored: 'Đã lưu một key kết thúc bằng {{hint}}. Để trống nếu muốn giữ nguyên.',
    videoCount: '{{count}} video',
    add: 'Thêm',
    adding: 'Đang thêm…',
    advanced: 'Nâng cao',
    audio: 'Âm thanh',
    auto: 'Tự động',
    autoAtHeight: 'Tự động ({{height}})',
    autoplay: 'Tự phát',
    budget: 'Giới hạn',
    categories: 'Danh mục',
    check: 'Kiểm tra',
    checking: 'Đang kiểm tra…',
    comments: 'Bình luận',
    connect: 'Kết nối',
    connected: 'Đã kết nối',
    dislike: 'Không thích',
    dismiss: 'Bỏ qua',
    // Apple's own terms for the two ends of a reverb mix, kept as they are on
    // the control: the Vietnamese words for them are longer than the slider.
    dryWet: 'Dry/Wet',
    environment: 'Không gian',
    evicted: 'Đã xoá',
    kept: 'Đang giữ',
    like: 'Thích',
    main: 'Chính',
    model: 'Model',
    mute: 'Tắt tiếng',
    name: 'Tên',
    narration: 'Lồng tiếng',
    off: 'Tắt',
    pause: 'Tạm dừng',
    play: 'Phát',
    playlist: 'Danh sách phát',
    preamp: 'Preamp',
    profile: 'Hồ sơ',
    queue: 'Hàng chờ',
    refreshing: 'Đang làm mới',
    resolution: 'Độ phân giải',
    savedFull: 'Đã lưu.',
    saving: 'Đang lưu…',
    scanning: 'Đang quét…',
    scans: 'Lượt quét',
    search: 'Tìm kiếm',
    seek: 'Tua',
    seeking: 'Đang tua…',
    settings: 'Cài đặt',
    share: 'Chia sẻ',
    shared: 'Đã chia sẻ',
    status: 'Trạng thái:',
    subscribe: 'Đăng ký',
    subscribed: 'Đã đăng ký',
    subtitles: 'Phụ đề',
    test: 'Thử',
    testing: 'Đang thử…',
    translated: 'Đã dịch',
    translating: 'Đang dịch…',
    translation: 'Dịch',
    unmute: 'Bật tiếng',
    unsaved: 'Đã bỏ lưu',
    used: 'Đã dùng',
    verified: 'Đã xác minh',
    voice: 'Giọng đọc',
    volume: 'Âm lượng',
    whosWatching: 'Ai đang xem?',
  },

  empty: {
    what_playlists: 'danh sách phát',
    what_history: 'lịch sử xem',
    what_savedVideos: 'video đã lưu',
    what_watchLater: 'Xem sau',
    what_storageUsage: 'dung lượng ổ đĩa',
    history: 'Chưa xem video nào. Xem xong thì video sẽ hiện ở đây.',
    saved: 'Chưa lưu video nào. Lưu từ menu của video hoặc từ trang Ổ đĩa.',
    subscriptions: 'Chưa theo dõi kênh nào. Mở một kênh rồi bấm Đăng ký.',
    noEvictable:
      'Không có video đã tải nào để xoá. Ảnh, phụ đề và thuyết minh tự được xoá khi cache đầy.',
    couldNotLoad: 'Không tải được {{what}}. Gateway có đang chạy không?',
    couldNotReachLibrary: 'Không kết nối được dịch vụ thư viện. Gateway có đang chạy không?',
  },

  storagePage: {
    fillsPast:
      'Khi cache đầy, thứ nào lâu chưa dùng nhất bị xoá trước. Đây là những video đã tải sẽ đến lượt; thông tin và lịch sử xem thì vẫn còn.',
    bannerFull:
      'Cache đang chiếm {{used}}, vượt giới hạn {{budget}}, và phần còn lại đang được giữ hoặc đang dùng. Hãy tăng giới hạn hoặc bỏ lưu bớt video.',
    manage: 'Quản lý ổ đĩa',
    addSomeone: 'Thêm người',
  },

  more: {
    linesProgress: '{{done}}/{{total}} dòng',
    etaLeft: 'còn {{eta}}',
    // No plural: the English had `line${count === 1 ? '' : 's'}`.
    tooFastLines: '{{count}} dòng dài quá, không đọc kịp',
    milliseconds: '{{ms}} ms',
    loadingMore: 'Đang tải thêm',
    loadMore: 'Xem thêm',
    countInLibrary: 'có {{count}} trong thư viện',
    mixOf: 'Tuyển tập — {{count}} video bạn xem nhiều nhất',
    videoSuggestionCount: '{{count}} video',
    useBuiltInShort: 'dùng mặc định',
    pinnedByName: 'Được ghim bởi {{name}}',
    upNextInSeconds: 'Video tiếp theo sau {{seconds}}',
    scanLine: '{{sources}} nguồn · thấy {{seen}} video · thêm {{added}}',
    linesLeft: '{{done}}/{{total}} dòng',
    secondsLeft: 'còn {{seconds}}',
    lineTooLong: 'dòng {{index}} dài quá, không đọc kịp',
    newBadgeShort: 'Mới',
    savedByAnyone: 'có người lưu, không bao giờ bị xoá',
    lastScanResult: 'Quét lần cuối: {{result}}',
    inYourLibrary: 'trong thư viện',
    mix: 'Tuyển tập',
    mixOfWhat: 'Tuyển tập — {{count}} video bạn xem nhiều nhất',
    folder: 'Thư mục',
    videosAreAt: 'Có {{total}} video đang nằm ở {{path}}. Đổi thư mục không làm chúng chuyển theo — sẽ phải tải lại từ đầu.',
    keepThemFirst: 'Muốn giữ thì tự chuyển chúng sang trước, rồi mới đổi ở đây.',
    changeAnyway: 'Vẫn đổi',
    lastScan: 'Quét lần cuối:',
    signedOutBanner: 'YouTube đã đăng xuất bạn — kênh đăng ký không còn được cập nhật.',
    lowerPreamp: 'Hạ preamp xuống nếu mấy dải được đẩy lên bị rè.',
    upNextIn: 'Video tiếp theo sau',
    pinnedBy: 'Được ghim bởi',
    reply: 'Trả lời',
    tryAgain: 'Thử lại',
    clearAll: 'Xoá hết',
    scanSummary: '{{sources}} nguồn · thấy {{seen}} video · thêm {{added}}',
    everythingShown: 'Đó là tất cả những gì trang chủ được đặt để hiện. <0>Chỉnh tỉ lệ</0> để mở rộng thêm.',
    nothingYetHome: 'Chưa có gì ở đây. Chủ đề được quét 12 tiếng một lần; bấm Làm mới để quét ngay. <0>Xem lại tỉ lệ trang chủ</0> — phần nào để 0% thì không hiện gì cả.',
    playlistUnopenable: 'Không mở được danh sách phát này. Có thể nó đã bị xoá, hoặc thuộc về tài khoản khác.',
    noPlaylistsYet: 'Chưa có danh sách phát nào. Kết nối tài khoản YouTube trong Cài đặt, lần quét sau chúng sẽ về.',
    linkNotVideo: 'Đường dẫn này không dẫn tới video hay kênh nào. Link danh sách phát thì chưa mở được ở đây.',
    resultsFor: 'Kết quả cho',
    onYouTube: 'Trên YouTube',
    modelsAvailable: 'Có {{count}} model.',
    videosCount: '{{count}} video',
    newBadge: 'Mới',
  },

  account: {
    openMenu: 'Tài khoản',
    // Not "Đang xem" — that means watching a video. This marks which profile
    // the browser is currently using.
    watching: 'Đang dùng',
    manageProfiles: 'Quản lý hồ sơ',
    youtubeAccount: 'Tài khoản YouTube',
  },

  cast: {
    button: 'Phát trên loa',
    pickerTitle: 'Phát trên loa',
    pickerEmpty: 'Chưa có loa nào trả lời.',
    loadingDevices: 'Đang tìm loa…',
    kindR1: 'Loa R1',
    kindGoogle: 'Loa Google',
    playingOn: 'Đang phát trên {{device}}',
    loadingOn: 'Đang mở trên {{device}}…',
    pausedOn: 'Đang tạm dừng trên {{device}}',
    play: 'Phát',
    pause: 'Tạm dừng',
    next: 'Bài tiếp',
    stop: 'Dừng',
    volume: 'Âm lượng',
    seek: 'Vị trí',
    queue: 'Sắp phát trên loa',
    nowPlaying: 'Đang phát',
    queueChanged: 'Hàng đợi vừa bị người khác sửa, đã tải lại.',
    failedStart: 'Không mở được loa.',
    offline: 'Loa không trả lời.',
    liveRefused: 'Không phát livestream lên loa được.',
    commandFailed: 'Loa không phản hồi.',
    ended: {
      taken_over: 'Loa đã chuyển sang nguồn khác.',
      stopped_on_device: 'Nhạc đã bị dừng ngay trên loa.',
      device_offline: 'Loa không còn trả lời.',
      failed: 'Loa không phát được hàng đợi này.',
      replaced: 'Có người khác vừa phát lên loa này.',
    },
  },
}
